/**
 * Shared replica-safe aggregation forms for dashboard metrics (OBS-GMD-10).
 *
 * Every BFF query that aggregates a per-entity gauge is built here. Each gauge
 * is exported by more than one process: every API-server replica exports the
 * same database-derived values, and every control-plane replica of a managed
 * cluster exports the same cluster values. The rule is dedupe, then sum: take
 * `max` over the labels that identify one entity (which drops the replica
 * copies), then add the entities. A plain `sum` counts each replica, and a
 * `max` over too few labels collapses distinct entities into one.
 *
 * - API-server gauges: platform/gateway-managed-cluster-attribution.spec.md
 *   GTW-ATTR-04.
 * - Control-plane gauges: platform/control-plane-observability.spec.md
 *   OBS-CPL-13.
 *
 * Instance scoping of control-plane and gateway series is not added here; the
 * metrics source adds its matchers to every selector where the query is sent
 * (OBS-GMD-09.03, `controlPlaneMetricsSource`).
 */

const labelNamePattern = /^[a-zA-Z_][a-zA-Z0-9_]*$/u;
const metricNamePattern = /^[a-zA-Z_:][a-zA-Z0-9_:]*$/u;
const namespacePattern = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u;

function checkMetric(metric: string): string {
  if (!metricNamePattern.test(metric)) {
    throw new Error("Invalid metric name");
  }
  return metric;
}

function checkLabels(labels: readonly string[]): string {
  for (const label of labels) {
    if (!labelNamePattern.test(label)) {
      throw new Error("Invalid metric label name");
    }
  }
  return labels.join(", ");
}

function checkNamespace(namespace: string): string {
  if (namespace.length > 63 || !namespacePattern.test(namespace)) {
    throw new Error("Invalid metrics namespace");
  }
  return namespace;
}

/** A label scope for one selector: one namespace, or a set of namespaces. */
export interface LabelScope {
  label: string;
  /** One value: an equality matcher. */
  value?: string;
  /**
   * A set of values: a regex matcher. An empty set matches no gateway
   * namespace, so the query returns no series.
   */
  values?: readonly string[];
}

function scopeMatcher(scope: LabelScope): string {
  checkLabels([scope.label]);
  if (scope.values !== undefined) {
    for (const value of scope.values) checkNamespace(value);
    return scope.values.length === 0
      ? `${scope.label}=""`
      : `${scope.label}=~${JSON.stringify(scope.values.join("|"))}`;
  }
  if (scope.value === undefined) {
    throw new Error("Metric label scope has no value");
  }
  return `${scope.label}=${JSON.stringify(checkNamespace(scope.value))}`;
}

/**
 * A series selector: the metric name with the given scopes and extra literal
 * matchers. Scopes whose value is undefined are left out.
 */
export function seriesSelector(
  metric: string,
  scopes: readonly (LabelScope | undefined)[] = [],
  matchers: readonly string[] = [],
): string {
  const parts = [
    ...scopes
      .filter(
        (scope): scope is LabelScope =>
          scope !== undefined &&
          (scope.value !== undefined || scope.values !== undefined),
      )
      .map(scopeMatcher),
    ...matchers,
  ];
  return parts.length === 0
    ? checkMetric(metric)
    : `${checkMetric(metric)}{${parts.join(",")}}`;
}

// --- API-server gauges (GTW-ATTR-04) ---------------------------------------

/** Scope of an API-server gauge query. */
export interface ApiServerScope {
  /**
   * The instance namespace (`PROMETHEUS_NAMESPACE`), matched on the scrape
   * `namespace` label. When it is not set, the instance namespace becomes one
   * of the entity labels so instances in one Prometheus stay distinct.
   */
  instanceNamespace?: string;
  /** Caller scoping: the gateway namespaces the user may see. */
  gatewayNamespaces?: readonly string[];
}

function apiServerSelector(metric: string, scope: ApiServerScope): string {
  return seriesSelector(metric, [
    scope.instanceNamespace === undefined
      ? undefined
      : { label: "namespace", value: scope.instanceNamespace },
    scope.gatewayNamespaces === undefined
      ? undefined
      : { label: "gateway_namespace", values: scope.gatewayNamespaces },
  ]);
}

function apiServerEntityLabels(
  labels: readonly string[],
  scope: ApiServerScope,
): string {
  return checkLabels(
    scope.instanceNamespace === undefined ? ["namespace", ...labels] : labels,
  );
}

/**
 * Per-gateway API-server gauge total, for example the active-sandbox total:
 * `sum(max by (managed_cluster, gateway_namespace) (<metric>{<scope>}))`.
 */
export function apiServerPerGatewayTotal(
  metric: string,
  scope: ApiServerScope = {},
): string {
  return `sum(max by (${apiServerEntityLabels(["managed_cluster", "gateway_namespace"], scope)}) (${apiServerSelector(metric, scope)}))`;
}

/**
 * Per-cluster phase gauge (`hypershell_gateways_total`) by phase:
 * `sum by (phase) (max by (managed_cluster, phase) (<metric>{<scope>}))`.
 */
export function apiServerPhaseTotals(
  metric: string,
  scope: ApiServerScope = {},
): string {
  return `sum by (phase) (max by (${apiServerEntityLabels(["managed_cluster", "phase"], scope)}) (${apiServerSelector(metric, scope)}))`;
}

/**
 * Per-cluster phase gauge added over every phase, for example the fleet total
 * trend: `sum(max by (managed_cluster, phase) (<metric>{<scope>}))`.
 */
export function apiServerPhaseTotal(
  metric: string,
  scope: ApiServerScope = {},
): string {
  return `sum(max by (${apiServerEntityLabels(["managed_cluster", "phase"], scope)}) (${apiServerSelector(metric, scope)}))`;
}

/**
 * Instance scalar (one value per instance, for example registered users):
 * `max(<metric>{namespace="<ns>"})`. Without an instance namespace the bare
 * metric is returned and the caller reduces the samples.
 */
export function apiServerInstanceScalar(
  metric: string,
  instanceNamespace?: string,
): string {
  if (!instanceNamespace) return checkMetric(metric);
  return `max(${apiServerSelector(metric, { instanceNamespace })})`;
}

/**
 * Labeled instance gauge: `max by (<labels>) (<metric>{namespace="<ns>"})`.
 * Without an instance namespace the bare metric is returned and the caller
 * reduces the samples by label.
 */
export function apiServerInstanceVector(
  metric: string,
  groupBy: readonly string[],
  instanceNamespace?: string,
): string {
  if (!instanceNamespace) return checkMetric(metric);
  return `max by (${checkLabels(groupBy)}) (${apiServerSelector(metric, { instanceNamespace })})`;
}

/**
 * Instance scalar that always deduplicates, also without an instance
 * namespace: `max(<metric>{<scope>})`.
 */
export function apiServerInstanceMax(
  metric: string,
  instanceNamespace?: string,
): string {
  return `max(${apiServerSelector(metric, { instanceNamespace })})`;
}

// --- Control-plane gauges (OBS-CPL-13) -------------------------------------

/**
 * Caller scope of a control-plane gauge query. Instance scoping is not part of
 * it: the metrics source for control-plane and gateway series adds the
 * instance matcher (the fleet instance label, or `k8s_namespace_name` on
 * `PROMETHEUS_URL`) to every selector (see `controlPlaneMetricsSource`).
 */
export interface ControlPlaneScope {
  /** The gateway namespaces the user may see. */
  gatewayNamespaces?: readonly string[];
}

function controlPlaneSelector(
  metric: string,
  scope: ControlPlaneScope,
): string {
  return seriesSelector(metric, [
    scope.gatewayNamespaces === undefined
      ? undefined
      : { label: "gateway_namespace", values: scope.gatewayNamespaces },
  ]);
}

/**
 * Per-gateway control-plane gauge (`gateway_sandbox_total`):
 * `sum(max by (hypershell_cluster_id, gateway_namespace) (<metric>{<scope>}))`.
 */
export function controlPlanePerGatewayTotal(
  metric: string,
  scope: ControlPlaneScope = {},
): string {
  return `sum(max by (hypershell_cluster_id, gateway_namespace) (${controlPlaneSelector(metric, scope)}))`;
}

/**
 * Per-cluster control-plane count, added across control planes:
 * `sum(max by (hypershell_cluster_id) (<metric>{<scope>}))`.
 */
export function controlPlanePerClusterTotal(
  metric: string,
  scope: ControlPlaneScope = {},
): string {
  return `sum(max by (hypershell_cluster_id) (${controlPlaneSelector(metric, scope)}))`;
}

/**
 * Per-cluster control-plane minimum or availability flag:
 * `min(max by (hypershell_cluster_id) (<metric>{<scope>}))`.
 */
export function controlPlanePerClusterMin(
  metric: string,
  scope: ControlPlaneScope = {},
): string {
  return `min(max by (hypershell_cluster_id) (${controlPlaneSelector(metric, scope)}))`;
}
