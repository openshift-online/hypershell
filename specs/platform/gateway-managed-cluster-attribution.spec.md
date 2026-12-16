# Gateway Managed-Cluster Attribution

**Status:** Active
**Applies to:** `components/api-server` gateway Prometheus collectors and DAO, `components/fleet-dashboard` BFF Prometheus source, `components/web-console` BFF active-sandbox queries

## Purpose

Attribute gateway and active-sandbox counts to the **managed cluster** (spoke) a
gateway actually runs on, rather than lumping every count under the hub instance
that emits the metric. A single hub `api-server` manages many managed clusters.
Both `hypershell_gateways_total` and `hypershell_gateways_active_sandboxes_total`
carry a `managed_cluster` label, sourced from the ManagedCluster the gateway
references, so counts can be grouped per spoke end to end.

The active-sandbox gauge is a per-gateway series. Every API-server replica emits
the same series, so a consumer removes the replica copies of each gateway first
and then adds the gateways. GTW-ATTR-04 defines the one aggregation that every
consumer uses, so all dashboards show the same active-sandbox number for the same
hub instance.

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
collector SHALL query the database once per scrape and emit one series for each
(`managed_cluster`, `gateway_namespace`) pair. The value of each series SHALL be
the sum of `active_sandbox_count` across that pair's live gateways, treating a
NULL count as zero. A managed cluster that hosts several gateways therefore has
several series, one for each Gateway namespace.

Every API-server replica SHALL emit the same series. The scrape adds replica
labels (for example `pod` and `instance`), so Prometheus can hold one copy of
each (`managed_cluster`, `gateway_namespace`) series for each replica. Consumers
SHALL aggregate the gauge as defined in GTW-ATTR-04.

A gateway whose `cluster_id` does not resolve to a registered ManagedCluster
SHALL contribute to `managed_cluster="unknown"`. When the database query fails,
the collector SHALL emit `prometheus.NewInvalidMetric`.

#### Scenario: GTW-ATTR-02.01 -- Active sandboxes are attributed per spoke and Gateway namespace

- GIVEN managed cluster `hyp0-spoke0` hosts the gateway in `ns-a` with 3 active sandboxes and the gateway in `ns-b` with 1 active sandbox
- AND managed cluster `hyp0-spoke1` hosts the gateway in `ns-c` with 1 active sandbox
- WHEN Prometheus scrapes the metrics endpoint of one API-server replica
- THEN the response SHALL contain `hypershell_gateways_active_sandboxes_total{managed_cluster="hyp0-spoke0",gateway_namespace="ns-a"}` with value `3`
- AND `hypershell_gateways_active_sandboxes_total{managed_cluster="hyp0-spoke0",gateway_namespace="ns-b"}` with value `1`
- AND `hypershell_gateways_active_sandboxes_total{managed_cluster="hyp0-spoke1",gateway_namespace="ns-c"}` with value `1`
- AND the sum of the values in that response SHALL be `5`, the hub's active-sandbox total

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

Every gateway counted by the hub SHALL appear under exactly one `managed_cluster`
value. After a consumer removes API-server replica copies, the sum of either
metric over the `managed_cluster` label SHALL equal the fleet-wide total for the
hub.

A consumer of `hypershell_gateways_active_sandboxes_total` SHALL first remove the
replica copies of each gateway series with `max by` over the labels that identify
one gateway, and SHALL then add the per-gateway values with `sum`. The inner
`max by` SHALL keep both `managed_cluster` and `gateway_namespace`. A consumer
SHALL NOT drop `gateway_namespace` before it adds values, because then only the
largest gateway on each managed cluster is counted.

Consumers SHALL use these canonical forms, where `<sel>` is the consumer's label
selector (for example the hub instance selector `namespace="hyp0"`, or an
authorized `gateway_namespace` set):

| Result | Canonical PromQL |
| --- | --- |
| Hub total | `sum(max by (managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{<sel>}))` |
| Per managed cluster | `sum by (managed_cluster) (max by (managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{<sel>}))` |

A consumer that reads more than one hub instance from one Prometheus (for example
the fleet dashboard) SHALL add the hub instance label, and any scrape-injected
label it reports, to both the inner `max by` and the outer `sum by`. For example,
with instance label `namespace` and scrape cluster label `cluster`:

`sum by (namespace, cluster, managed_cluster) (max by (namespace, cluster, managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{namespace=~"<instances>"}))`

Instant queries and range queries for the same result SHALL use the same
expression.

The scrape-injected hub identity labels (`cluster`, `provider`, `region`) SHALL
keep their hub meaning and SHALL NOT be reinterpreted as spoke identity. Consumers
that attribute counts to a spoke SHALL use `managed_cluster`, never the
scrape-injected `cluster` label.

#### Scenario: GTW-ATTR-04.01 -- Fleet totals sum across managed clusters

- GIVEN a hub with gateways in several phases across several managed clusters
- WHEN a consumer computes the per-phase total of `hypershell_gateways_total` after it removes replica copies
- THEN each per-phase total SHALL equal the number of the hub's gateways in that phase

#### Scenario: GTW-ATTR-04.02 -- Active-sandbox totals count every gateway once

- GIVEN two API-server replicas of hub `hyp0` each emit `hypershell_gateways_active_sandboxes_total` with `{managed_cluster="hyp0-spoke0",gateway_namespace="ns-a"}` = `3`, `{managed_cluster="hyp0-spoke0",gateway_namespace="ns-b"}` = `1`, and `{managed_cluster="hyp0-spoke1",gateway_namespace="ns-c"}` = `1`
- WHEN a consumer evaluates the per-managed-cluster canonical form with selector `namespace="hyp0"`
- THEN the result for `hyp0-spoke0` SHALL be `4`
- AND the result for `hyp0-spoke1` SHALL be `1`
- AND the hub-total canonical form SHALL evaluate to `5`

#### Scenario: GTW-ATTR-04.03 -- Multi-instance totals keep each hub separate

- GIVEN one Prometheus holds the active-sandbox series of hub `hyp0` and hub `hyp1`, with two replica copies of each series
- WHEN the fleet dashboard evaluates the multi-instance canonical form
- THEN each row SHALL carry exactly one hub instance and one managed cluster
- AND each row SHALL equal the sum of the Gateway namespace values of that managed cluster in that hub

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

The BFF SHALL compute active sandboxes with the multi-instance canonical form of
GTW-ATTR-04 for each of these values:

- The per-managed-cluster active-sandbox count on each topology node card.
- The instance active-sandbox total. This total SHALL equal the sum of the
  instance's per-managed-cluster rows.
- The instance active-sandbox history.
- The per-managed-cluster active-sandbox history.

The BFF SHALL read the label names of the active-sandbox gauge from these
optional settings:

| Setting | Accepted values | Default | Meaning |
| --- | --- | --- | --- |
| `FD_SANDBOX_METRIC` | A Prometheus metric name | `hypershell_gateways_active_sandboxes_total` | The per-gateway active-sandbox gauge |
| `FD_INSTANCE_LABEL` | A Prometheus label name | `namespace` | The label that names the hub instance |
| `FD_CLUSTER_LABEL` | A Prometheus label name | `cluster` | The scrape-injected label that names the hub's physical cluster |
| `FD_MANAGED_CLUSTER_LABEL` | A Prometheus label name | `managed_cluster` | The application-emitted label that names the managed cluster |
| `FD_SANDBOX_GATEWAY_LABEL` | A Prometheus label name | `gateway_namespace` | The application-emitted label that names the Gateway namespace of each series |

When a setting is omitted or empty, the BFF SHALL use its default. The label in
`FD_SANDBOX_GATEWAY_LABEL` SHALL be in the inner `max by` of every active-sandbox
query, so that the BFF removes only replica copies and keeps every gateway.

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

#### Scenario: GTW-ATTR-05.03 -- Node card counts every gateway on its managed cluster

- GIVEN Prometheus holds two replica copies of `hypershell_gateways_active_sandboxes_total{namespace="hyp0",managed_cluster="hyp0-spoke0",gateway_namespace="ns-a"}` = `3` and `{namespace="hyp0",managed_cluster="hyp0-spoke0",gateway_namespace="ns-b"}` = `1`
- AND two replica copies of `{namespace="hyp0",managed_cluster="hyp0-spoke1",gateway_namespace="ns-c"}` = `1`
- AND no other `hyp0` active-sandbox series exist
- WHEN the BFF builds the fleet view for `hyp0` with default settings
- THEN the `hyp0-spoke0` node card SHALL show `4` active sandboxes
- AND the `hyp0-spoke1` node card SHALL show `1`
- AND the `hyp0` instance active-sandbox total SHALL be `5`
- AND the latest point of the `hyp0` instance history and of each per-managed-cluster history SHALL show the same values

#### Scenario: GTW-ATTR-05.04 -- Gateway namespace label is configurable

- GIVEN `FD_SANDBOX_GATEWAY_LABEL` is set to `gw_ns`
- AND the active-sandbox gauge carries the Gateway namespace in the label `gw_ns`
- WHEN the BFF builds the fleet view
- THEN every active-sandbox query SHALL keep `gw_ns` in its inner `max by`
- AND each node card SHALL show the sum of all gateways on its managed cluster

---

### Requirement: GTW-ATTR-06 -- Verification

The API server SHALL include unit tests for the gateway phase and active-sandbox
collectors (or their DAO methods) covering: per-managed-cluster grouping, gapless
canonical phases per managed cluster, the `other` phase bucket, the
`managed_cluster="unknown"` bucket for unresolved `cluster_id`s, and that the sum
across managed clusters equals the fleet total.

The fleet-dashboard BFF SHALL include tests asserting that gateway and
active-sandbox counts are grouped by `managed_cluster` and that per-instance
totals are preserved. The active-sandbox fixtures SHALL carry the Gateway
namespace label, SHALL have two or more gateways on at least one managed cluster,
and SHALL have two replica copies of each series. The tests SHALL assert the
per-managed-cluster counts, the instance total, the instance history, and the
per-managed-cluster history.

The web-console BFF SHALL include tests that evaluate the active-sandbox
aggregation against a fixture with two gateways on one managed cluster and two
replica copies of each series. The tests SHALL assert that the result is the sum
of the gateways. Tests that only compare query strings SHALL NOT be the only
coverage of the aggregation.

An active-sandbox test SHALL fail when the query drops the Gateway namespace from
the inner `max by`.

#### Scenario: GTW-ATTR-06.01 -- CI exercises per-spoke attribution

- GIVEN a fixture with gateways across two managed clusters plus one unresolved `cluster_id`
- WHEN collector and BFF tests run
- THEN they SHALL assert per-managed-cluster counts, the `unknown` bucket, and that the summed total matches the fleet total

#### Scenario: GTW-ATTR-06.02 -- CI rejects an aggregation that counts only the largest gateway

- GIVEN a fixture where `hyp0-spoke0` hosts `ns-a` with 3 active sandboxes and `ns-b` with 1, and each series has two replica copies
- WHEN the web-console BFF and fleet-dashboard BFF tests run against a query that removes replica copies by `managed_cluster` only
- THEN the tests SHALL fail because the `hyp0-spoke0` result is `3`, not `4`

---

### Requirement: GTW-ATTR-07 -- Web-Console Active-Sandbox Aggregation

The web-console BFF SHALL compute every active-sandbox value from
`hypershell_gateways_active_sandboxes_total` with the canonical forms of
GTW-ATTR-04. These values include:

- The homepage platform-overview active-sandbox total (`homepage.spec.md`
  WEB-HOME-07).
- The operational dashboard active-sandbox value and its hourly and daily trends
  (`operational-dashboard.spec.md` WEB-OPS-06, `gateway-sandbox-active-trends.spec.md`
  OBS-SBXT-04, OBS-SBXT-05).
- The usage dashboard active-sandbox values (`usage-dashboard.spec.md` WEB-USE-08).
- The cost dashboard mean active sandboxes (`cost-dashboard.spec.md`).

The BFF SHALL build these expressions from one shared aggregation helper, so that
the surfaces cannot use different aggregations. Each surface SHALL keep its own
selector: the hub instance selector from `PROMETHEUS_NAMESPACE` when it is set,
and the authorized `gateway_namespace` set for the usage dashboard.

For the same hub instance, the same authorized scope, and the same evaluation
time, the homepage, the operational dashboard, and the usage dashboard for an
administrator with all gateways in scope SHALL report the same active-sandbox
total. The fleet dashboard instance total for that hub (GTW-ATTR-05) SHALL also be
equal to it.

#### Scenario: GTW-ATTR-07.01 -- Dashboards report the same active-sandbox total

- GIVEN Prometheus holds two replica copies of each active-sandbox series of hub `hyp0`, with `hyp0-spoke0` hosting `ns-a` = `3` and `ns-b` = `1`, and `hyp0-spoke1` hosting `ns-c` = `1`
- AND `PROMETHEUS_NAMESPACE` is `hyp0`
- WHEN an administrator reads the homepage platform overview, the operational dashboard, and the usage dashboard with all gateways in scope
- THEN each surface SHALL report `5` active sandboxes
- AND the latest hourly and daily operational-dashboard trend points SHALL report `5`
