# Gateway Managed-Cluster Attribution

**Status:** Active
**Applies to:** `components/api-server` gateway Prometheus collectors and DAO, `components/web-console` BFF metric queries, `components/fleet-dashboard` BFF Prometheus source

## Purpose

Attribute gateway and active-sandbox counts to the **managed cluster** (spoke) a
gateway actually runs on, rather than lumping every count under the hub instance
that emits the metric. A single hub `api-server` manages many managed clusters.
Both `hypershell_gateways_total` and `hypershell_gateways_active_sandboxes_total`
carry a `managed_cluster` label, sourced from the ManagedCluster the gateway
references, so counts can be grouped per spoke end to end.

### Three identities, kept distinct

HyperShell topology involves three separate identities that this spec must not
conflate:

| Identity                | Example       | Where it appears                                |
| ----------------------- | ------------- | ----------------------------------------------- |
| Physical OCP cluster    | `hypc-ibm-00` | GitOps directory / `topology.json`              |
| Hub instance            | `hyp0`        | Prometheus `namespace` label; the scrape target |
| Managed cluster (spoke) | `hyp0-spoke0` | ManagedCluster registry `Name`                  |

The `cluster`, `provider`, and `region` labels already present on hub metrics are
**scrape-injected hub identity** (always the hub, e.g. `hyp0` → `hypc-ibm-00`),
not the spoke a gateway runs on. The `managed_cluster` label is
**application-emitted** and names the spoke. Managed clusters self-register from
GitOps, so a ManagedCluster registry `Name` equals its GitOps spoke name; that
name is therefore the stable join key between these metrics and the fleet
topology.

### Relationship to other specifications

| Concern                                                 | This spec                                      | Related spec                                                    |
| ------------------------------------------------------- | ---------------------------------------------- | --------------------------------------------------------------- |
| Gateway phase counts (fleet-wide)                       | Adds the per-spoke dimension                   | `platform/gateway-metrics-dashboard.spec.md` (OBS-GMD-01, OBS-GMD-05) |
| Active sandbox counts (fleet-wide)                      | Adds the per-spoke dimension                   | `platform/gateway-sandbox-active-trends.spec.md`                |
| Replica-safe aggregation of API-server gauges           | Owns the expression forms (GTW-ATTR-04)        | `platform/gateway-metrics-dashboard.spec.md` (OBS-GMD-10)       |
| Replica-safe aggregation of control-plane gauges        | Out of scope                                   | `platform/control-plane-observability.spec.md` (OBS-CPL-13)     |
| Managed cluster inventory (registry totals)             | Out of scope                                   | `platform/platform-inventory.spec.md`                           |
| Map rendering of spokes (nest co-located / link remote) | Out of scope; this spec delivers the data only | `web-console/operational-dashboard.spec.md`                     |

Rendering per-spoke counts on the map -
including resolving co-located versus remote spokes against topology - is
downstream work that consumes the data this spec exposes.

## Requirements

### Requirement: GTW-ATTR-01 -- Managed-Cluster Label on the Gateway Phase Gauge

The API server gateway phase collector SHALL add a `managed_cluster` label to
`hypershell_gateways_total`, in addition to the existing `phase` label. The label
value SHALL be the `Name` of the ManagedCluster referenced by each gateway's
`cluster_id`.

The collector SHALL continue to query the database once per scrape and SHALL
group gateway counts by both managed cluster and phase. For every managed cluster
that has at least one gateway, the collector SHALL emit all canonical phases from
`gatewayhealth.PhaseStrings()` for that managed cluster - including phases whose
count is zero - so a per-spoke phase series never has gaps while that spoke has
any gateway. The collector SHALL also emit the `other` phase bucket per managed
cluster for gateways whose stored phase is outside the canonical vocabulary, so
the per-spoke total never silently under-reports.

A gateway whose `cluster_id` does not resolve to a registered ManagedCluster
(for example a soft-deleted or unknown cluster) SHALL be attributed to
`managed_cluster="unknown"` rather than dropped, so the sum across managed
clusters always equals the fleet total.

When the database query fails, the collector SHALL emit
`prometheus.NewInvalidMetric` so the scrape registers as failed, preserving the
behavior of `platform/gateway-metrics-dashboard.spec.md` OBS-GMD-01.

#### Scenario: GTW-ATTR-01.01 -- Gateways on different spokes are attributed separately

- GIVEN three `Running` gateways reference ManagedCluster `hyp0-spoke0` and two reference `hyp0-spoke1`
- WHEN Prometheus scrapes the API server `/metrics` endpoint
- THEN the response SHALL contain `hypershell_gateways_total{phase="Running",managed_cluster="hyp0-spoke0"}` with value `3`
- AND `hypershell_gateways_total{phase="Running",managed_cluster="hyp0-spoke1"}` with value `2`

#### Scenario: GTW-ATTR-01.02 -- Canonical phases are gapless per spoke

- GIVEN managed cluster `hyp0-spoke0` has gateways only in the `Running` phase
- WHEN Prometheus scrapes the metrics endpoint
- THEN `hypershell_gateways_total{phase="Failed",managed_cluster="hyp0-spoke0"}` SHALL be present with value `0`
- AND every other canonical phase SHALL be present for `hyp0-spoke0`

#### Scenario: GTW-ATTR-01.03 -- Gateway on an unresolved cluster is bucketed, not dropped

- GIVEN a gateway references a `cluster_id` with no matching ManagedCluster row
- WHEN Prometheus scrapes the metrics endpoint
- THEN that gateway SHALL be counted under `managed_cluster="unknown"`
- AND the sum of `hypershell_gateways_total` across all `managed_cluster` values SHALL equal the fleet total

---

### Requirement: GTW-ATTR-02 -- Managed-Cluster Label on the Active-Sandbox Gauge

The API server active-sandbox collector SHALL add `managed_cluster` and
`gateway_namespace` labels to `hypershell_gateways_active_sandboxes_total`. The
collector SHALL query the database once per scrape and emit, for each managed
cluster and Gateway namespace, the sum of `active_sandbox_count` across that
group's live gateways, treating a NULL count as zero.

A gateway whose `cluster_id` does not resolve to a registered ManagedCluster
SHALL contribute to `managed_cluster="unknown"`. When the database query fails,
the collector SHALL emit `prometheus.NewInvalidMetric`.

#### Scenario: GTW-ATTR-02.01 -- Active sandboxes are attributed per spoke and per gateway

- GIVEN two gateways on `hyp0-spoke0`, in namespaces `openshell-aaaaaaaaaaaaaaaa` and `openshell-bbbbbbbbbbbbbbbb`, with 3 and 1 active sandboxes
- AND one gateway on `hyp0-spoke1` with 1 active sandbox
- WHEN Prometheus scrapes the metrics endpoint
- THEN `hypershell_gateways_active_sandboxes_total{managed_cluster="hyp0-spoke0",gateway_namespace="openshell-aaaaaaaaaaaaaaaa"}` SHALL be `3`
- AND `hypershell_gateways_active_sandboxes_total{managed_cluster="hyp0-spoke0",gateway_namespace="openshell-bbbbbbbbbbbbbbbb"}` SHALL be `1`
- AND the per-managed-cluster result for `hyp0-spoke0`, aggregated as in GTW-ATTR-04, SHALL be `4`
- AND the per-managed-cluster result for `hyp0-spoke1` SHALL be `1`
- AND the fleet result, aggregated as in GTW-ATTR-04, SHALL be `5`

---

### Requirement: GTW-ATTR-03 -- Name Resolution from the Managed-Cluster Registry

The API server SHALL resolve each gateway's `managed_cluster` label value from
the ManagedCluster registry record referenced by the gateway's `cluster_id`,
using the registry `Name`. Because managed clusters self-register from GitOps,
this `Name` equals the GitOps spoke name, making it the stable join key for
downstream topology correlation.

Name resolution SHALL run inside the single per-scrape query path and SHALL NOT
issue one registry lookup per gateway. Resolution of all referenced
`cluster_id`s to names SHALL be bounded by the number of distinct managed
clusters, not the number of gateways.

#### Scenario: GTW-ATTR-03.01 -- Label value matches the registry name

- GIVEN a ManagedCluster registered with `Name: "hyp0-spoke0"` and a gateway referencing its `cluster_id`
- WHEN the collector emits the gateway's metric
- THEN the sample SHALL carry `managed_cluster="hyp0-spoke0"`

---

### Requirement: GTW-ATTR-04 -- Fleet Aggregation Across Managed Clusters

After replica copies are deduplicated, summing either metric over the
`managed_cluster` label SHALL yield the fleet-wide total for the hub: every
gateway counted by the hub SHALL appear under exactly one `managed_cluster`
value.

Each API-server replica exports a full copy of every series, and Prometheus can
scrape more than one replica at the same time (more than one replica, or a
rollout with surge). A consumer of an API-server gauge (the web-console BFF and
the fleet-dashboard BFF) SHALL first deduplicate the replica copies of each
entity with `max` over the entity labels of the gauge, and then add the
entities. A consumer SHALL NOT add the replica copies with a plain `sum`, and
SHALL NOT deduplicate over fewer labels than the entity labels (that keeps only
the largest entity):

| Gauge class | Series | Entity labels | Canonical expression (single instance) |
| --- | --- | --- | --- |
| Per-gateway | `hypershell_gateways_active_sandboxes_total` | `managed_cluster`, `gateway_namespace` | `sum(max by (managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{<selector>}))` |
| Per-cluster phase | `hypershell_gateways_total` | `managed_cluster`, `phase` | `sum(max by (managed_cluster, phase) (hypershell_gateways_total{<selector>}))`; phase counts use `sum by (phase) (...)` as the outer aggregation |
| Instance scalar | `hypershell_users_registered_total`, `hypershell_users_unique_logins_last_7_days_total`, `hypershell_managed_clusters_total` | none | `max(<series>{<selector>})` |

`<selector>` holds the instance scope of the query. In the web-console BFF it is
`namespace="<PROMETHEUS_NAMESPACE>"` when `PROMETHEUS_NAMESPACE` is set, and for
a scoped caller it also holds a `gateway_namespace` matcher for the caller's
authorized gateways. A query that is not scoped to one instance (no
`PROMETHEUS_NAMESPACE` in the web-console BFF, or every fleet-dashboard query)
SHALL keep the instance label in both the inner and the outer aggregation, so
copies are merged only within one instance. For example, the unscoped web-console
form of the per-gateway expression is
`sum(max by (namespace, managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total))`.

The scrape-injected hub identity labels (`cluster`, `provider`, `region`) SHALL
keep their hub meaning and SHALL NOT be reinterpreted as spoke identity. Consumers
that attribute counts to a spoke SHALL use `managed_cluster`, never the
scrape-injected `cluster` label.

#### Scenario: GTW-ATTR-04.01 -- Fleet totals sum across managed clusters

- GIVEN a hub with gateways in several phases across several managed clusters
- WHEN a consumer computes `sum by (phase) (max by (managed_cluster, phase) (hypershell_gateways_total{...}))`
- THEN each per-phase total SHALL equal the number of the hub's gateways in that phase

#### Scenario: GTW-ATTR-04.02 -- Replica copies are not added

- GIVEN two API-server replicas are scraped at the same time
- AND each replica exports `hypershell_gateways_active_sandboxes_total` with `3` for (`hyp0-spoke0`, `openshell-aaaaaaaaaaaaaaaa`), `1` for (`hyp0-spoke0`, `openshell-bbbbbbbbbbbbbbbb`), and `1` for (`hyp0-spoke1`, `openshell-cccccccccccccccc`)
- WHEN a consumer computes the fleet active-sandbox total
- THEN the result SHALL be `5`
- AND it SHALL NOT be `10` (replica copies added) or `4` (only the largest gateway on each managed cluster)

#### Scenario: GTW-ATTR-04.03 -- Instance scalars are not added

- GIVEN two API-server replicas of one instance each export `hypershell_users_registered_total` with value `42`
- WHEN a consumer computes the registered-user count of that instance
- THEN the result SHALL be `42`

---

### Requirement: GTW-ATTR-05 -- BFF Attribution by Managed Cluster

The fleet-dashboard BFF Prometheus source SHALL group gateway phase counts and
active-sandbox counts by the `managed_cluster` label rather than by the
scrape-injected `cluster` label. The BFF SHALL expose, per hub instance, the
per-managed-cluster gateway and active-sandbox counts so the dashboard can
attribute them to the correct spoke.

Per-instance and fleet-wide totals surfaced by the BFF SHALL remain unchanged by
this grouping. A managed-cluster breakdown with no gateways SHALL contribute no
rows rather than synthesizing zero-count spokes.

The fleet-dashboard queries cover several instances. They SHALL aggregate as in
GTW-ATTR-04 and keep the instance label (`FD_INSTANCE_LABEL`) in both the inner
and the outer aggregation:

| Value | Expression form |
| --- | --- |
| Gateway phase counts per managed cluster (instant and history) | `sum by (<instance>, <managed_cluster>, phase) (max by (<instance>, <managed_cluster>, phase) (<gateway metric>{...}))` |
| Gateway phase counts per instance (history) | `sum by (<instance>, phase) (max by (<instance>, <managed_cluster>, phase) (<gateway metric>{...}))` |
| Active sandboxes per managed cluster (node cards, instant and history) | `sum by (<instance>, <cluster>, <managed_cluster>) (max by (<instance>, <cluster>, <managed_cluster>, <gateway namespace>) (<sandbox metric>{...}))` |
| Active sandboxes per instance (instant and history) | the sum of the per-managed-cluster values of that instance |
| Registered users, unique logins, managed clusters | `max by (<instance>) (<series>{...})` |

`<gateway namespace>` is the label set by `FD_SANDBOX_GATEWAY_LABEL`. The setting
is optional; its default is `gateway_namespace`, the label of GTW-ATTR-02. Each
node card SHALL show the sum of all gateways on its managed cluster, and the
instance total SHALL equal the sum of its node cards.

#### Scenario: GTW-ATTR-05.01 -- BFF reports counts per managed cluster

- GIVEN Prometheus holds `hypershell_gateways_total{managed_cluster="hyp0-spoke0"}` and `{managed_cluster="hyp0-spoke1"}` under hub instance `hyp0`
- WHEN the BFF builds the fleet view for `hyp0`
- THEN it SHALL report gateway counts for `hyp0-spoke0` and `hyp0-spoke1` separately
- AND the sum of the per-managed-cluster counts SHALL equal the `hyp0` instance total

#### Scenario: GTW-ATTR-05.02 -- Scrape-injected cluster label is not used for attribution

- GIVEN every `hyp0` sample carries the scrape-injected `cluster="hypc-ibm-00"` label
- WHEN the BFF attributes gateway counts to spokes
- THEN it SHALL group by `managed_cluster`, not `cluster`
- AND a spoke's counts SHALL NOT be attributed to the hub's physical cluster

#### Scenario: GTW-ATTR-05.03 -- Node card adds every gateway on its managed cluster

- GIVEN two API-server replicas of `hyp0` each export `hypershell_gateways_active_sandboxes_total` with `3` and `1` for two gateways on `hyp0-spoke0` and `1` for one gateway on `hyp0-spoke1`
- WHEN the BFF builds the fleet view for `hyp0`
- THEN the `hyp0-spoke0` node card SHALL show `4` sandboxes
- AND the `hyp0-spoke1` node card SHALL show `1` sandbox
- AND the `hyp0` instance total and the latest sandbox history point SHALL be `5`

#### Scenario: GTW-ATTR-05.04 -- Instance scalars and phase counts are not doubled

- GIVEN two API-server replicas of `hyp0` each export `hypershell_users_registered_total = 42` and `hypershell_gateways_total{managed_cluster="hyp0-spoke0",phase="Running"} = 7`
- WHEN the BFF builds the fleet view for `hyp0`
- THEN the user count SHALL be `42`
- AND the `Running` gateway count for `hyp0-spoke0` SHALL be `7`

---

### Requirement: GTW-ATTR-06 -- Verification

The API server SHALL include unit tests for the gateway phase and active-sandbox
collectors (or their DAO methods) covering: per-managed-cluster grouping, gapless
canonical phases per managed cluster, the `other` phase bucket, the
`managed_cluster="unknown"` bucket for unresolved `cluster_id`s, and that the sum
across managed clusters equals the fleet total.

The fleet-dashboard BFF SHALL include tests asserting that gateway and
active-sandbox counts are grouped by `managed_cluster` and that per-instance
totals are preserved. The test fixtures SHALL use the `gateway_namespace` label,
two or more gateways on one managed cluster, and two replica copies of each
series. The tests SHALL assert the per-managed-cluster sandbox counts, the
instance sandbox total, the instance sandbox history, the per-managed-cluster
sandbox history, the phase counts, and the user, login, and managed-cluster
counts.

#### Scenario: GTW-ATTR-06.01 -- CI exercises per-spoke attribution

- GIVEN a fixture with gateways across two managed clusters plus one unresolved `cluster_id`
- WHEN collector and BFF tests run
- THEN they SHALL assert per-managed-cluster counts, the `unknown` bucket, and that the summed total matches the fleet total
