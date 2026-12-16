import type { QueryClient } from "@tanstack/react-query";

import type { GatewayNavigationOptions } from "../gateway-ui-provider";

import type {
  GatewayListRequest,
  GatewayRecord,
} from "../application/gateway-types";
import { normalizeGatewayPlacementClusterIds } from "../application/gateway-placement";
import type { GatewayConnection } from "./gateway-connections";
import { gatewayStatusAppearance } from "./gateway-connections";

export const gatewayListQueryRoot = ["gateways", "list"] as const;
export const gatewayPlacementQueryRoot = ["gateways", "placements"] as const;
export const gatewayPlacementStaleMilliseconds = 60_000;
export const gatewaySearchDebounceMilliseconds = 250;
export const gatewayStatusPollMilliseconds = 5_000;
// Upper bound for polling a settled routed gateway that needs its console
// address or runtime version. The clock starts when the UI first sees the
// missing data. It does not use the gateway creation time. This rule lets an
// existing gateway get a full wait window and prevents polling without an end.
export const gatewayConsoleReadyDeadlineMilliseconds = 600_000;

// Canonical Gateway phase vocabulary emitted by the control plane, lowercased.
// Single source of truth on the console side, mirroring the Go gatewayhealth
// package (components/api-server/pkg/gatewayhealth). See
// specs/platform/gateway-phase-vocabulary.spec.md; keep in sync when the
// canonical phases change.
export const gatewayCanonicalPhases = {
  pending: "pending",
  provisioning: "provisioning",
  running: "running",
  degraded: "degraded",
  failed: "failed",
} as const;

// TitleCase canonical phases for metrics and API labels. Derived from the same
// vocabulary as gatewayhealth.PhaseStrings() in lifecycle order.
export const gatewayCanonicalPhaseStrings = [
  "Pending",
  "Provisioning",
  "Running",
  "Degraded",
  "Failed",
] as const;

export type GatewayCanonicalPhase =
  (typeof gatewayCanonicalPhaseStrings)[number];

// Recoverable (non-terminal) canonical phases keep the UI polling. The extra
// transitional descriptors (reconciling/updating) are tolerated in case they
// surface through the free-form health status, but the canonical phase set above
// is the source of truth for classification.
const gatewayPollingStates = new Set<string>([
  gatewayCanonicalPhases.pending,
  gatewayCanonicalPhases.provisioning,
  gatewayCanonicalPhases.degraded,
  "reconciling",
  "updating",
]);
// The canonical terminal-failure phase; "error" is tolerated from free-form
// status text.
const gatewayFailedLifecycleStates = new Set<string>([
  gatewayCanonicalPhases.failed,
  "error",
]);

export interface GatewayDisplayStatusCounts {
  degraded: number;
  failed: number;
  healthy: number;
  provisioning: number;
}

export const gatewayDisplayStatusKeys = [
  "healthy",
  "provisioning",
  "degraded",
  "failed",
] as const satisfies readonly (keyof GatewayDisplayStatusCounts)[];

type GatewayDisplayStatusKey = (typeof gatewayDisplayStatusKeys)[number];

type GatewayLifecycleRecord = Pick<GatewayRecord, "phase" | "status">;

/** Status label shown in the gateway list for a phase/status pair. */
export function resolveGatewayDisplayStatus(
  phase?: string,
  status?: string,
): string {
  const phaseValue = phase?.trim() ?? "";
  const normalizedPhase = phaseValue.toLocaleLowerCase();
  const healthStatus = status?.trim() ?? "";

  if (
    phaseValue &&
    (gatewayPollingStates.has(normalizedPhase) ||
      gatewayFailedLifecycleStates.has(normalizedPhase))
  ) {
    return phaseValue;
  }

  return healthStatus || phaseValue || "Provisioning";
}

function gatewayDisplayStatusBucket(
  displayStatus: string,
): GatewayDisplayStatusKey {
  const normalized = displayStatus.trim().toLocaleLowerCase();

  if (normalized === "healthy") {
    return "healthy";
  }
  if (
    normalized === "provisioning" ||
    normalized === "pending" ||
    normalized === "reconciling" ||
    normalized === "updating"
  ) {
    return "provisioning";
  }
  if (normalized === "degraded") {
    return "degraded";
  }
  if (normalized === "failed" || normalized === "error") {
    return "failed";
  }

  switch (gatewayStatusAppearance(displayStatus)) {
    case "success":
      return "healthy";
    case "warning":
      return "degraded";
    case "danger":
      return "failed";
    case "progress":
    case "pending":
      return "provisioning";
    default:
      return "provisioning";
  }
}

/** Aggregates gateway list rows into dashboard status buckets. */
export function aggregateGatewayDisplayStatusCounts(
  gateways: readonly GatewayLifecycleRecord[],
): GatewayDisplayStatusCounts {
  const counts: GatewayDisplayStatusCounts = {
    degraded: 0,
    failed: 0,
    healthy: 0,
    provisioning: 0,
  };

  for (const gateway of gateways) {
    const bucket = gatewayDisplayStatusBucket(
      resolveGatewayDisplayStatus(gateway.phase, gateway.status),
    );
    counts[bucket] += 1;
  }

  return counts;
}

/** Maps fleet-wide Prometheus phase counts into dashboard display buckets. */
export function gatewayPhaseCountsToDisplayStatusCounts(
  counts: Record<GatewayCanonicalPhase, number>,
): GatewayDisplayStatusCounts {
  const displayCounts: GatewayDisplayStatusCounts = {
    degraded: 0,
    failed: 0,
    healthy: 0,
    provisioning: 0,
  };

  for (const phase of gatewayCanonicalPhaseStrings) {
    const bucket = gatewayDisplayStatusBucket(
      resolveGatewayDisplayStatus(phase, undefined),
    );
    displayCounts[bucket] += counts[phase];
  }

  return displayCounts;
}

type GatewayConsoleRecord = Pick<
  GatewayRecord,
  "phase" | "status" | "externalDns" | "consoleUrl" | "gatewayVersion"
>;

// Lowercased, non-empty lifecycle states (phase and health status) of a gateway.
function gatewayLifecycleStates(gateway: GatewayConsoleRecord): string[] {
  return [gateway.phase, gateway.status]
    .map((value) => value?.trim().toLocaleLowerCase() ?? "")
    .filter(Boolean);
}

// True when a gateway has settled (reached a routed steady state, not
// transitional and not failed) with an external endpoint but no console URL yet:
// a per-gateway console reaches Running before its pod can serve, and the control
// plane publishes console_address only once that pod is Ready. This is the
// time-independent part of "awaiting a console"; the polling deadline is applied
// separately against the observed wait-start (withinConsoleReadyDeadline).
function gatewayAwaitingConsoleEligible(
  gateway: GatewayConsoleRecord,
  states: readonly string[],
): boolean {
  const routed = Boolean(gateway.externalDns?.trim());
  const consolePublished = Boolean(gateway.consoleUrl?.trim());
  const transitional =
    states.length === 0 ||
    states.some((value) => gatewayPollingStates.has(value));
  const failed = states.some((value) =>
    gatewayFailedLifecycleStates.has(value),
  );
  return routed && !consolePublished && !transitional && !failed;
}

// True when a routed gateway has settled but the control plane has not yet
// published the runtime version that the installation command needs.
function gatewayAwaitingVersionEligible(
  gateway: GatewayConsoleRecord,
  states: readonly string[],
): boolean {
  const routed = Boolean(gateway.externalDns?.trim());
  const versionPublished = Boolean(gateway.gatewayVersion?.trim());
  const transitional =
    states.length === 0 ||
    states.some((value) => gatewayPollingStates.has(value));
  const failed = states.some((value) =>
    gatewayFailedLifecycleStates.has(value),
  );
  return routed && !versionPublished && !transitional && !failed;
}

// Resolves the timestamp for the bounded wait for console connection data. The
// wait stays active while a settled routed gateway needs its console address or
// runtime version. It ends when both values arrive, or when the gateway becomes
// transitional, fails, or has no route.
export function resolveConsoleWaitStart(
  gateway: GatewayConsoleRecord,
  now: number,
  previousStart: number | undefined,
): number | undefined {
  const states = gatewayLifecycleStates(gateway);
  if (
    !gatewayAwaitingConsoleEligible(gateway, states) &&
    !gatewayAwaitingVersionEligible(gateway, states)
  ) {
    return undefined;
  }
  return previousStart ?? now;
}

export function gatewayNeedsStatusPolling(
  gateway: GatewayConsoleRecord,
  consoleWaitStartedAt?: number,
  now: number = Date.now(),
): boolean {
  const states = gatewayLifecycleStates(gateway);

  if (
    states.length === 0 ||
    states.some((value) => gatewayPollingStates.has(value))
  ) {
    return true;
  }

  // Keep polling during the bounded wait for a console address or runtime
  // version.
  return (
    (gatewayAwaitingConsoleEligible(gateway, states) ||
      gatewayAwaitingVersionEligible(gateway, states)) &&
    withinConsoleReadyDeadline(consoleWaitStartedAt, now)
  );
}

// Reports whether the connection-data polling window is still open. An invalid
// start time is outside the window, so polling cannot continue without a bound.
function withinConsoleReadyDeadline(
  consoleWaitStartedAt: number | undefined,
  now: number,
): boolean {
  if (
    consoleWaitStartedAt === undefined ||
    Number.isNaN(consoleWaitStartedAt)
  ) {
    return false;
  }
  return now - consoleWaitStartedAt < gatewayConsoleReadyDeadlineMilliseconds;
}

// Shared deadline primitive for views that already know a gateway is routed and
// settled (e.g. the detail header, gated by isGatewayReadyToConnect) and only
// need to distinguish "console still provisioning" from "console unavailable". A
// gateway not yet observed awaiting a console (undefined start) is still
// provisioning, not unavailable.
export function isGatewayConsolePastDeadline(
  consoleWaitStartedAt: number | undefined,
  now: number = Date.now(),
): boolean {
  if (consoleWaitStartedAt === undefined) {
    return false;
  }
  return !withinConsoleReadyDeadline(consoleWaitStartedAt, now);
}

// True when a routed gateway has settled (not transitional, not failed) without
// a console URL and the console-ready polling window (anchored on when
// console-waiting began) has elapsed, so the UI can surface a terminal "console
// unavailable" state instead of an indefinite "provisioning" spinner.
export function gatewayConsoleUnavailable(
  gateway: GatewayConsoleRecord,
  consoleWaitStartedAt?: number,
  now: number = Date.now(),
): boolean {
  const states = gatewayLifecycleStates(gateway);
  if (!gatewayAwaitingConsoleEligible(gateway, states)) {
    return false;
  }
  return !withinConsoleReadyDeadline(consoleWaitStartedAt, now);
}

export function gatewayListQueryKey(request: GatewayListRequest) {
  return [
    ...gatewayListQueryRoot,
    request.page,
    request.size,
    request.search,
    request.sortField,
    request.sortDirection,
    request.onlyMine ?? false,
    request.searchCreatedBy ?? false,
  ] as const;
}

/** Navigation options that carry a deleted gateway's name to the list. */
export function deletedGatewayNavigation(
  gatewayName: string,
): GatewayNavigationOptions {
  return { state: { deletedGatewayName: gatewayName } };
}

export function gatewayQueryKey(gatewayId: string) {
  return ["gateways", "detail", gatewayId] as const;
}

/**
 * Reconciles the query cache after one or more gateways are deleted: it evicts
 * each deleted gateway's detail cache so a stale detail view cannot linger, then
 * invalidates the gateway list so pagination and totals refetch from the
 * authoritative source. The per-row delete (WEB-UIEX-06) and the bulk delete
 * (WEB-UIEX-08) share this single step so both reconcile the cache identically.
 */
export async function reconcileGatewayCachesAfterDelete(
  queryClient: QueryClient,
  deletedGatewayIds: readonly string[],
): Promise<void> {
  for (const gatewayId of deletedGatewayIds) {
    queryClient.removeQueries({
      exact: true,
      queryKey: gatewayQueryKey(gatewayId),
    });
  }
  await queryClient.invalidateQueries({ queryKey: gatewayListQueryRoot });
}

export function gatewayPlacementQueryKey(search: string) {
  return [...gatewayPlacementQueryRoot, "search", search.trim()] as const;
}

export function gatewayPlacementDetailQueryKey(clusterId: string) {
  return [...gatewayPlacementQueryRoot, "detail", clusterId] as const;
}

export function gatewayPlacementBatchQueryKey(clusterIds: readonly string[]) {
  const normalizedClusterIds = normalizeGatewayPlacementClusterIds(clusterIds);
  return [
    ...gatewayPlacementQueryRoot,
    "batch",
    ...normalizedClusterIds,
  ] as const;
}

type GatewayApiPayload = Omit<
  GatewayRecord,
  "externalDns" | "phase" | "status"
> &
  Partial<Pick<GatewayRecord, "externalDns" | "phase" | "status">>;

const gatewayHttpsScheme = "https";

function gatewayEndpoint(gateway: GatewayApiPayload): string | undefined {
  const externalDns = gateway.externalDns?.trim() ?? "";
  if (!externalDns) {
    return undefined;
  }
  if (/^https?:\/\//iu.test(externalDns)) {
    return externalDns;
  }

  return `${gatewayHttpsScheme}://${externalDns}${externalDns.includes(":") ? "" : ":443"}`;
}

export function toGatewayConnection(
  gateway: GatewayApiPayload,
): GatewayConnection {
  const clusterId = gateway.clusterId.trim();
  const phase = gateway.phase?.trim() ?? "";
  const status = resolveGatewayDisplayStatus(phase, gateway.status);

  return {
    ...(typeof gateway.canManageServices === "boolean"
      ? { canManageServices: gateway.canManageServices }
      : {}),
    ...(typeof gateway.exposedServiceCount === "number"
      ? { exposedServiceCount: gateway.exposedServiceCount }
      : {}),
    ...(typeof gateway.activeSandboxCount === "number"
      ? { activeSandboxCount: gateway.activeSandboxCount }
      : {}),
    ...(typeof gateway.canDelete === "boolean"
      ? { canDelete: gateway.canDelete }
      : {}),
    ...(typeof gateway.canEdit === "boolean"
      ? { canEdit: gateway.canEdit }
      : {}),
    clusterId,
    // The name is resolved from the ManagedCluster the id references.
    clusterName: "",
    ...(gateway.clusterType ? { clusterType: gateway.clusterType } : {}),
    ...(gateway.consoleUrl ? { consoleUrl: gateway.consoleUrl } : {}),
    ...(gateway.createdAt ? { createdAt: gateway.createdAt } : {}),
    ...(gateway.createdBy ? { createdBy: gateway.createdBy } : {}),
    ...(gateway.createdByServiceAccountId
      ? { createdByServiceAccountId: gateway.createdByServiceAccountId }
      : {}),
    endpoint: gatewayEndpoint(gateway),
    ...(gateway.gatewayVersion?.trim()
      ? { gatewayVersion: gateway.gatewayVersion.trim() }
      : {}),
    id: gateway.id,
    name: gateway.name,
    ...(gateway.oidcAudience ? { oidcAudience: gateway.oidcAudience } : {}),
    ...(gateway.oidcClientId ? { oidcClientId: gateway.oidcClientId } : {}),
    ...(gateway.oidcIssuer ? { oidcIssuer: gateway.oidcIssuer } : {}),
    ...(phase ? { phase } : {}),
    status: status || "Provisioning",
  };
}
