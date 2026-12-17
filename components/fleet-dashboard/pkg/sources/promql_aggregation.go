package sources

import (
	"fmt"
	"strings"
)

// This file is the single source of the PromQL aggregation forms the fleet
// dashboard uses for API-server gauges (gateway-managed-cluster-attribution.spec.md
// GTW-ATTR-04/05, gateway-metrics-dashboard.spec.md OBS-GMD-10).
//
// Every API-server replica exports a full copy of each series, and Prometheus can
// scrape more than one replica at once. A consumer therefore first deduplicates the
// replica copies of each entity with `max` over the entity labels of the gauge, and
// only then adds the entities. Adding the copies with a plain `sum` multiplies the
// result by the replica count; deduplicating over fewer labels than the entity
// labels keeps only the largest entity. No query in this package writes its own
// deduplication expression: it calls one of the helpers below.

// promRegexSelector returns `metric{label=~"re"}`, the instance-scoped series
// selector every fleet query uses.
func promRegexSelector(metric, label, re string) string {
	return fmt.Sprintf("%s{%s=~%q}", metric, label, re)
}

// dedupeSum is the per-entity gauge form:
//
//	sum by (<outerBy>) (max by (<entityBy>) (<selector>))
//
// entityBy SHALL hold every label that identifies one entity of the gauge (plus
// the instance label and any label kept in outerBy), so the inner max merges only
// replica copies of the same entity. outerBy is the grouping of the result.
func dedupeSum(outerBy, entityBy []string, selector string) string {
	return fmt.Sprintf("sum by (%s) (max by (%s) (%s))", promLabelList(outerBy), promLabelList(entityBy), selector)
}

// instanceScalar is the instance-scalar gauge form (one value per instance, the
// same in every replica copy):
//
//	max by (<by>) (<selector>)
func instanceScalar(by []string, selector string) string {
	return fmt.Sprintf("max by (%s) (%s)", promLabelList(by), selector)
}

// promLabelList joins grouping labels, dropping repeats (two settings can name the
// same label) while keeping the first-seen order.
func promLabelList(labels []string) string {
	seen := make(map[string]bool, len(labels))
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	return strings.Join(out, ", ")
}

// The typed builders below apply the helpers to the three API-server gauge
// classes of GTW-ATTR-04, keeping the instance label (FD_INSTANCE_LABEL) in both
// the inner and the outer aggregation because every fleet query spans several
// instances (GTW-ATTR-05). instRE is the instance alternation from discovery.

// gatewayPhaseExpr aggregates the per-cluster phase gauge (entity labels:
// managed cluster, phase). outerBy is the result grouping and SHALL be a subset
// of {instance, managed cluster, phase}.
func (p *Prometheus) gatewayPhaseExpr(instRE string, outerBy ...string) string {
	return dedupeSum(outerBy,
		[]string{p.instLabel, p.managedClusterLabel, "phase"},
		promRegexSelector(p.metric, p.instLabel, instRE))
}

// activeSandboxExpr aggregates the per-gateway active-sandbox gauge (entity
// labels: managed cluster, gateway namespace; the hub cluster label is kept so
// node cards can carry it). outerBy is the result grouping and SHALL be a subset
// of {instance, cluster, managed cluster}.
func (p *Prometheus) activeSandboxExpr(instRE string, outerBy ...string) string {
	return dedupeSum(outerBy,
		[]string{p.instLabel, p.clusterLabel, p.managedClusterLabel, p.sandboxGatewayLabel},
		promRegexSelector(p.sandboxMetric, p.instLabel, instRE))
}

// instanceScalarExpr aggregates an instance-scalar gauge (registered users,
// unique logins, managed clusters) to one value per instance.
func (p *Prometheus) instanceScalarExpr(metric, instRE string) string {
	return instanceScalar([]string{p.instLabel}, promRegexSelector(metric, p.instLabel, instRE))
}
