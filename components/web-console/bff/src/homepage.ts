import { queryAuthorizedGatewayInventory } from "./authorized-gateway-metrics.js";
import {
  type GatewaySandboxesCounts,
  queryGatewaySandboxes,
} from "./metrics-gateway-sandboxes.js";
import type { ControlPlaneMetricsSettings } from "./metrics-source.js";

const homepageListPageSize = 100;
const clusterHeartbeatMaxAgeMs = 5 * 60 * 1000;

export interface HomepageAttentionEntry {
  gatewayId: string;
  name: string;
  reason: string;
  status: string;
}

export interface HomepageGatewayHealth {
  attention: readonly HomepageAttentionEntry[];
  attentionCount: number;
  healthy: number;
  total: number;
}

export interface HomepageSummary {
  gatewayHealth: HomepageGatewayHealth | { available: false };
  quickCreate?: {
    placement: { excludedSelector?: string[]; selector: string[] };
  };
}

export interface HomepageClusterAvailability {
  healthy: number;
  total: number;
  unhealthyClusters: readonly {
    name: string;
    reason: string;
    status: string;
  }[];
}

export interface HomepagePlatformOverview {
  clusters: HomepageClusterAvailability | { available: false };
  gatewayStatuses:
    | { available: true; counts: Record<string, number>; total: number }
    | { available: false };
  sandboxStatuses:
    | { available: true; counts: Record<string, number>; total: number }
    | { available: false };
}

interface GatewayListItem {
  id?: string;
  name?: string;
  phase?: string;
  status?: string;
}

const healthyGatewayStatuses = new Set([
  "active",
  "available",
  "healthy",
  "ready",
  "running",
  "succeeded",
]);

interface ManagedClusterItem {
  capabilities?: string[];
  id?: string;
  last_seen_at?: string;
  name?: string;
  oidc_subject?: string;
  status?: string;
}

interface ListPage<T> {
  items?: T[];
  page?: number;
  total?: number;
}

async function fetchJson<T>(
  url: URL,
  accessToken: string | undefined,
  timeoutMs: number,
): Promise<T> {
  const response = await fetch(url, {
    headers: accessToken ? { authorization: `Bearer ${accessToken}` } : {},
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!response.ok) {
    throw new Error(
      `Homepage source request failed: ${String(response.status)}`,
    );
  }
  return (await response.json()) as T;
}

function validateListPage<T>(
  page: ListPage<T>,
  requestedPage: number,
  expectedTotal: number | undefined,
): void {
  const total = page.total ?? 0;
  const expectedItems = Math.min(
    homepageListPageSize,
    Math.max(0, total - (requestedPage - 1) * homepageListPageSize),
  );
  if (
    page.page !== requestedPage ||
    total < 0 ||
    (page.items?.length ?? 0) !== expectedItems ||
    (expectedTotal !== undefined && total !== expectedTotal)
  ) {
    throw new Error("Homepage list response was inconsistent");
  }
}

async function listAll<T>(
  apiOrigin: string,
  pathname: string,
  accessToken: string | undefined,
  timeoutMs: number,
): Promise<readonly T[]> {
  const items: T[] = [];
  let page = 1;
  let total: number | undefined;
  for (;;) {
    const url = new URL(pathname, apiOrigin);
    url.searchParams.set("page", String(page));
    url.searchParams.set("size", String(homepageListPageSize));
    const body = await fetchJson<ListPage<T>>(url, accessToken, timeoutMs);
    validateListPage(body, page, total);
    items.push(...(body.items ?? []));
    total = body.total ?? 0;
    if (
      (body.items?.length ?? 0) < homepageListPageSize ||
      page * homepageListPageSize >= total
    ) {
      return items;
    }
    page += 1;
  }
}

async function queryGatewayHealth(
  apiOrigin: string,
  accessToken: string | undefined,
  timeoutMs: number,
): Promise<HomepageGatewayHealth> {
  const gateways = await listAll<GatewayListItem>(
    apiOrigin,
    "/api/hypershell/v1/gateways",
    accessToken,
    timeoutMs,
  );
  let healthy = 0;
  const attention: HomepageAttentionEntry[] = [];
  for (const gateway of gateways) {
    const phase = gateway.phase?.trim() ?? "Unknown";
    const status = gateway.status?.trim() ?? phase;
    if (
      phase.toLocaleLowerCase() === "running" &&
      healthyGatewayStatuses.has(status.toLocaleLowerCase())
    ) {
      healthy += 1;
      continue;
    }
    attention.push({
      gatewayId: gateway.id ?? "",
      name: gateway.name ?? gateway.id ?? "",
      reason: gateway.status?.trim() ?? "Gateway is not running",
      status,
    });
  }
  return {
    attention,
    attentionCount: attention.length,
    healthy,
    total: gateways.length,
  };
}

async function queryClusterAvailability(
  apiOrigin: string,
  accessToken: string | undefined,
  timeoutMs: number,
): Promise<HomepageClusterAvailability> {
  const clusters = await listAll<ManagedClusterItem>(
    apiOrigin,
    "/api/hypershell/v1/managed_clusters",
    accessToken,
    timeoutMs,
  );
  const now = Date.now();
  let healthy = 0;
  const unhealthyClusters: {
    name: string;
    reason: string;
    status: string;
  }[] = [];
  for (const cluster of clusters) {
    const lastSeen = cluster.last_seen_at
      ? Date.parse(cluster.last_seen_at)
      : NaN;
    const age = now - lastSeen;
    const fresh =
      Number.isFinite(age) && age >= 0 && age < clusterHeartbeatMaxAgeMs;
    const status = cluster.status?.trim() ?? "Unknown";
    if (fresh) {
      healthy += 1;
      continue;
    }
    unhealthyClusters.push({
      name: cluster.name ?? cluster.id ?? "",
      reason: "Cluster heartbeat is stale",
      status,
    });
  }
  return { healthy, total: clusters.length, unhealthyClusters };
}

function clusterIsConnected(cluster: ManagedClusterItem, now: number): boolean {
  const lastSeen = cluster.last_seen_at
    ? Date.parse(cluster.last_seen_at)
    : NaN;
  const age = now - lastSeen;
  return (
    Boolean(cluster.oidc_subject) &&
    Number.isFinite(age) &&
    age >= 0 &&
    age < clusterHeartbeatMaxAgeMs
  );
}

async function queryQuickCreatePlacement(
  apiOrigin: string,
  accessToken: string | undefined,
  timeoutMs: number,
): Promise<{ excludedSelector?: string[]; selector: string[] }> {
  const clusters = await listAll<ManagedClusterItem>(
    apiOrigin,
    "/api/hypershell/v1/managed_clusters",
    accessToken,
    timeoutMs,
  );
  const now = Date.now();
  const connected = clusters.filter((cluster) =>
    clusterIsConnected(cluster, now),
  );

  // WEB-HOME-12: a connected cluster advertising provider/kind takes
  // precedence; Quick Create submits the ordinary Kind capability selector.
  const kindCluster = connected.some((cluster) =>
    (cluster.capabilities ?? []).includes("provider/kind"),
  );
  if (kindCluster) {
    return { selector: ["provider/kind"] };
  }

  const publicIbmWithoutKata = connected.some((cluster) => {
    const capabilities = new Set(cluster.capabilities ?? []);
    return (
      capabilities.has("network/public") &&
      capabilities.has("provider/ibm") &&
      !capabilities.has("runtime/kata")
    );
  });
  if (publicIbmWithoutKata) {
    return {
      excludedSelector: ["runtime/kata"],
      selector: ["network/public", "provider/ibm"],
    };
  }
  throw new Error("Quick create placement is unavailable");
}

export async function queryHomepageSummary(
  apiOrigin: string,
  accessToken: string | undefined,
  timeoutMs: number,
): Promise<HomepageSummary> {
  const [gatewayHealth, quickCreatePlacement] = await Promise.allSettled([
    queryGatewayHealth(apiOrigin, accessToken, timeoutMs),
    queryQuickCreatePlacement(apiOrigin, accessToken, timeoutMs),
  ]);

  return {
    gatewayHealth:
      gatewayHealth.status === "fulfilled"
        ? gatewayHealth.value
        : { available: false },
    ...(quickCreatePlacement.status === "fulfilled"
      ? { quickCreate: { placement: quickCreatePlacement.value } }
      : {}),
  };
}

/**
 * WEB-HOME-07: the active-sandbox lifecycle buckets. Expiring, idle, and
 * orphaned sandboxes are part of the active total, so `active` is the
 * remainder and the bucket counts add up to the total, as the operational
 * dashboard's Sandbox status donut computes them (WEB-OPS-16).
 */
export function sandboxLifecycleCounts(
  sandboxes: GatewaySandboxesCounts,
): Record<string, number> {
  const lifecycle: Record<string, number> = {
    ...(sandboxes.expiring_sandboxes !== undefined
      ? { expiring: sandboxes.expiring_sandboxes }
      : {}),
    ...(sandboxes.idle_sandboxes !== undefined
      ? { idle: sandboxes.idle_sandboxes }
      : {}),
    ...(sandboxes.orphaned_sandboxes !== undefined
      ? { orphaned: sandboxes.orphaned_sandboxes }
      : {}),
  };
  const lifecycleTotal = Object.values(lifecycle).reduce(
    (sum, count) => sum + count,
    0,
  );

  return {
    active: Math.max(0, sandboxes.active_sandboxes - lifecycleTotal),
    ...lifecycle,
  };
}

export async function queryHomepagePlatformOverview(
  apiOrigin: string,
  accessToken: string | undefined,
  apiTimeoutMs: number,
  metrics: ControlPlaneMetricsSettings,
  prometheusTimeoutMs: number,
): Promise<HomepagePlatformOverview> {
  const [gateways, sandboxes, clusters] = await Promise.allSettled([
    queryAuthorizedGatewayInventory(apiOrigin, accessToken, apiTimeoutMs),
    queryGatewaySandboxes(metrics, prometheusTimeoutMs),
    queryClusterAvailability(apiOrigin, accessToken, apiTimeoutMs),
  ]);

  return {
    clusters:
      clusters.status === "fulfilled" ? clusters.value : { available: false },
    gatewayStatuses:
      gateways.status === "fulfilled"
        ? {
            available: true,
            counts: gateways.value.counts,
            total: gateways.value.total,
          }
        : { available: false },
    sandboxStatuses:
      sandboxes.status === "fulfilled"
        ? {
            available: true,
            counts: sandboxLifecycleCounts(sandboxes.value),
            total: sandboxes.value.active_sandboxes,
          }
        : { available: false },
  };
}
