import type {
  PolicyFinding,
  PolicyFindingCounts,
  PolicyFindingOutcome,
  PolicyFleetDefaults,
  PolicyMode,
  PolicyRenderedRule,
  PolicyRolloutCondition,
} from "@openshift-online/hypershell-gateway-management-ui";

/*
 * Application-owned types and ports for the platform policy admin panel
 * (WEB-PADM-01..12). React, TanStack Query, the BFF, and the generated SDK stay
 * outside this boundary (UIS-HEX); the API adapter maps transport records and
 * errors into these types.
 */

/** The gateways a policy applies to (PLAT-PGP-01). */
export interface PlatformPolicyTarget {
  all: boolean;
  exclude: readonly string[];
  gatewayIds: readonly string[];
}

/**
 * Rollout of one policy on one targeted gateway: a row of the policy gateways
 * sub-collection (PLAT-PGP-22/23).
 */
export interface PlatformPolicyGatewayStatus {
  appliedRevision?: string;
  condition: PolicyRolloutCondition;
  effectiveMode: PolicyMode;
  gatewayId: string;
  /** Joined on the server when the caller may read the gateway; otherwise absent. */
  gatewayName?: string;
  message?: string;
  /** The true total from the server (PLAT-PGP-16), not capped by the 20-name sample. */
  nonCompliantSandboxCount: number;
  revision?: string;
  wouldReject24h: number;
}

/** Server-computed rollout counts over live gateways (PLAT-PGP-22). */
export interface PlatformPolicyRolloutCounts {
  applied: number;
  pending: number;
  total: number;
  unsupported: number;
}

/** Sortable columns of the policy gateways sub-collection (PLAT-PGP-23). */
export type PlatformPolicyGatewaySortField =
  "condition" | "gateway_name" | "would_reject_24h";

export type PlatformPolicyGatewaySortDirection = "asc" | "desc";

/**
 * Longest gateway search text the console accepts and the adapter sends. With
 * quote doubling and percent-encoding of multi-byte characters the search
 * stays well inside the 2 KiB URL bound for every input (UIS-PERF-02 rule 1).
 */
export const platformPolicyGatewaySearchMaxLength = 50;

/** One page request of the policy gateways sub-collection (PLAT-PGP-23). */
export interface PlatformPolicyGatewaysRequest {
  condition?: PolicyRolloutCondition;
  direction?: PlatformPolicyGatewaySortDirection;
  page: number;
  /** Gateway name or id text; the adapter bounds its length. */
  search?: string;
  size: number;
  sortField?: PlatformPolicyGatewaySortField;
}

export interface PlatformPolicyGatewaysPage {
  items: readonly PlatformPolicyGatewayStatus[];
  page: number;
  size: number;
  total: number;
}

/** One of the at most 10 most affected gateways of an impact summary. */
export interface PlatformPolicyImpactGateway {
  condition: PolicyRolloutCondition;
  gatewayId: string;
  /** Joined on the server when the caller may read the gateway; otherwise absent. */
  gatewayName?: string;
  message?: string;
  wouldReject24h: number;
}

/** Server-computed impact of an enforcement change (PLAT-PGP-24). */
export interface PlatformPolicyEnforcementImpact {
  affectedGateways: number;
  gateways: number;
  pendingGateways: number;
  topGateways: readonly PlatformPolicyImpactGateway[];
  unsupportedGateways: number;
  wouldAddDefaults24h: number;
  wouldReject24h: number;
}

export interface PlatformPolicyDiagnostic {
  /** 1-based line of the offending statement; 0 when no line applies. */
  line: number;
  message: string;
  statement: number;
  suggestion?: string;
}

export interface PlatformPolicy {
  builtIn: boolean;
  cedar: string;
  createdAt?: string;
  description?: string;
  documentationUrl?: string;
  effectiveMode: PolicyMode;
  enforcementMode: PolicyMode;
  findingsLast24h: PolicyFindingCounts;
  id: string;
  name: string;
  rendered: readonly PolicyRenderedRule[];
  rollout: PlatformPolicyRolloutCounts;
  target: PlatformPolicyTarget;
  updatedAt?: string;
  userMessage: string;
}

/** The global enforcement toggle and fleet defaults (PLAT-DATA-29). */
export interface PlatformPolicySettings {
  defaults: PolicyFleetDefaults;
  mode: PolicyMode;
  schemaVersion: string;
  updatedAt?: string;
  updatedBy?: string;
}

/** Fields an author edits; a new policy is always stored in audit mode. */
export interface PlatformPolicyDraft {
  cedar: string;
  description: string;
  documentationUrl: string;
  name: string;
  target: PlatformPolicyTarget;
  userMessage: string;
}

export interface PlatformPolicyUpdate extends Partial<PlatformPolicyDraft> {
  enforcementMode?: PolicyMode;
}

/** A test request; missing values take the fleet defaults (WEB-PADM-08). */
export interface PlatformPolicyTestRequest {
  cpuLimit?: string;
  cpuRequest?: string;
  gpuCount?: number;
  image?: string;
  memoryLimit?: string;
  memoryRequest?: string;
  roles?: readonly string[];
  sandboxName?: string;
}

export interface PlatformPolicyEvaluationInput {
  cedar: string;
  documentationUrl?: string;
  name?: string;
  request?: PlatformPolicyTestRequest;
  userMessage?: string;
}

/** Validation, rendering, and test-request result of the editor dry run. */
export interface PlatformPolicyEvaluation {
  defaults: PolicyFleetDefaults;
  denialText: string;
  diagnostics: readonly PlatformPolicyDiagnostic[];
  forbidsDefaults: boolean;
  rejectingStatements: readonly number[];
  rendered: readonly PolicyRenderedRule[];
  requestAllowed: boolean;
  valid: boolean;
}

export interface PlatformPolicyFindingsRequest {
  gatewayId?: string;
  /** Direction of the `occurred_at` order; newest first by default. */
  order?: PlatformPolicyGatewaySortDirection;
  outcome?: PolicyFindingOutcome;
  page: number;
  size: number;
}

/** A finding with the server-joined gateway name (PLAT-PGP-21). */
export interface PlatformPolicyFinding extends PolicyFinding {
  gatewayName?: string;
}

export interface PlatformPolicyFindingsPage {
  items: readonly PlatformPolicyFinding[];
  page: number;
  size: number;
  total: number;
}

export type PlatformPolicyFailureKind =
  | "cancelled"
  | "conflicted"
  | "denied"
  | "invalid"
  | "not-found"
  | "unavailable"
  | "unknown";

/**
 * Typed operation error. `403` maps to `denied` (never retried, WEB-PADM-01)
 * and `409` to `conflicted` (WEB-PADM-10). `reason` carries the server's
 * validation message for `invalid` only; it never holds credentials.
 */
export class PlatformPolicyOperationError extends Error {
  readonly kind: PlatformPolicyFailureKind;
  readonly operationId?: string;
  readonly reason?: string;

  constructor(
    kind: PlatformPolicyFailureKind,
    options: ErrorOptions & { operationId?: string; reason?: string } = {},
  ) {
    super(`Platform policy operation failed: ${kind}`, options);
    this.name = "PlatformPolicyOperationError";
    this.kind = kind;
    this.operationId = options.operationId;
    this.reason = options.reason;
  }
}

export interface PlatformPolicyInvocationContext {
  correlationId: string;
  signal?: AbortSignal;
}

/** Driven port for the HyperShell platform policy API. */
export interface PlatformPolicyControlPlane {
  createPolicy(
    draft: PlatformPolicyDraft,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicy>;
  deletePolicy(
    policyId: string,
    context: PlatformPolicyInvocationContext,
  ): Promise<void>;
  evaluatePolicy(
    input: PlatformPolicyEvaluationInput,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicyEvaluation>;
  getPolicy(
    policyId: string,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicy>;
  getEnforcementImpact(
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicyEnforcementImpact>;
  getPolicyEnforcementImpact(
    policyId: string,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicyEnforcementImpact>;
  getSettings(
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicySettings>;
  listFindings(
    policyId: string,
    request: PlatformPolicyFindingsRequest,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicyFindingsPage>;
  listPolicies(
    context: PlatformPolicyInvocationContext,
  ): Promise<readonly PlatformPolicy[]>;
  listPolicyGateways(
    policyId: string,
    request: PlatformPolicyGatewaysRequest,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicyGatewaysPage>;
  updatePolicy(
    policyId: string,
    update: PlatformPolicyUpdate,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicy>;
  updateSettings(
    mode: PolicyMode,
    context: PlatformPolicyInvocationContext,
  ): Promise<PlatformPolicySettings>;
}

/** Whether the caller may administer platform policies (WEB-PADM-01). */
export type PlatformPolicyAccess = "authorized" | "denied";

/** Driving port used by the admin panel presentation adapters. */
export interface PlatformPolicyOperations {
  /**
   * Resolves the caller's policy-admin authority. `platform-policy:admin` is a
   * database RoleBinding, not a JWT realm role, so the console asks the API
   * (the enforcement point, SEC-RBAC-30) instead of reading session roles.
   */
  checkAccess(signal?: AbortSignal): Promise<PlatformPolicyAccess>;
  /** Publishes the confirmed global mode change before it is written. */
  confirmModeChange(from: PolicyMode, to: PolicyMode): void;
  createPolicy(
    draft: PlatformPolicyDraft,
    signal?: AbortSignal,
  ): Promise<PlatformPolicy>;
  deletePolicy(policyId: string, signal?: AbortSignal): Promise<void>;
  evaluatePolicy(
    input: PlatformPolicyEvaluationInput,
    signal?: AbortSignal,
  ): Promise<PlatformPolicyEvaluation>;
  /** The global enforcement impact summary (PLAT-PGP-24). */
  getEnforcementImpact(
    signal?: AbortSignal,
  ): Promise<PlatformPolicyEnforcementImpact>;
  getPolicy(policyId: string, signal?: AbortSignal): Promise<PlatformPolicy>;
  /** One policy's enforcement impact summary (PLAT-PGP-24). */
  getPolicyEnforcementImpact(
    policyId: string,
    signal?: AbortSignal,
  ): Promise<PlatformPolicyEnforcementImpact>;
  getSettings(signal?: AbortSignal): Promise<PlatformPolicySettings>;
  listFindings(
    policyId: string,
    request: PlatformPolicyFindingsRequest,
    signal?: AbortSignal,
  ): Promise<PlatformPolicyFindingsPage>;
  listPolicies(signal?: AbortSignal): Promise<readonly PlatformPolicy[]>;
  /** One page of a policy's gateways sub-collection (PLAT-PGP-23). */
  listPolicyGateways(
    policyId: string,
    request: PlatformPolicyGatewaysRequest,
    signal?: AbortSignal,
  ): Promise<PlatformPolicyGatewaysPage>;
  setGlobalMode(
    mode: PolicyMode,
    signal?: AbortSignal,
  ): Promise<PlatformPolicySettings>;
  updatePolicy(
    policyId: string,
    update: PlatformPolicyUpdate,
    signal?: AbortSignal,
  ): Promise<PlatformPolicy>;
}

/** Application-owned port for nondeterministic workflow context. */
export interface PlatformPolicyRuntime {
  createCorrelationId(): string;
  createTraceId(): string;
  now(): string;
}
