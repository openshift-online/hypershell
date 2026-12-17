package sources

import (
	"testing"
)

// TestAggregationHelperForms pins the exact expression each helper emits.
func TestAggregationHelperForms(t *testing.T) {
	if got, want := dedupeSum([]string{"a", "b"}, []string{"a", "b", "c"}, `m{a=~"x"}`),
		`sum by (a, b) (max by (a, b, c) (m{a=~"x"}))`; got != want {
		t.Errorf("dedupeSum = %q, want %q", got, want)
	}
	if got, want := instanceScalar([]string{"a"}, `m{a=~"x"}`), `max by (a) (m{a=~"x"})`; got != want {
		t.Errorf("instanceScalar = %q, want %q", got, want)
	}
	// Two settings naming the same label must not repeat it in a grouping.
	if got, want := promLabelList([]string{"a", "b", "a"}), "a, b"; got != want {
		t.Errorf("promLabelList = %q, want %q", got, want)
	}
	if got, want := promRegexSelector("m", "namespace", "x|y"), `m{namespace=~"x|y"}`; got != want {
		t.Errorf("promRegexSelector = %q, want %q", got, want)
	}
}

// TestTypedBuildersMatchSpecForms checks each fleet query against the expression
// table of gateway-managed-cluster-attribution.spec.md GTW-ATTR-05, with the
// config default label names.
func TestTypedBuildersMatchSpecForms(t *testing.T) {
	p := defaultPrometheus("", nil)
	const re = "inst-a|inst-b"
	tests := []struct {
		name, got, want string
	}{
		{
			"phase per managed cluster",
			p.gatewayPhaseExpr(re, "namespace", "managed_cluster", "phase"),
			`sum by (namespace, managed_cluster, phase) (max by (namespace, managed_cluster, phase) (hypershell_gateways_total{namespace=~"inst-a|inst-b"}))`,
		},
		{
			"phase per instance",
			p.gatewayPhaseExpr(re, "namespace", "phase"),
			`sum by (namespace, phase) (max by (namespace, managed_cluster, phase) (hypershell_gateways_total{namespace=~"inst-a|inst-b"}))`,
		},
		{
			"sandboxes per managed cluster",
			p.activeSandboxExpr(re, "namespace", "cluster", "managed_cluster"),
			`sum by (namespace, cluster, managed_cluster) (max by (namespace, cluster, managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{namespace=~"inst-a|inst-b"}))`,
		},
		{
			"sandboxes per instance",
			p.activeSandboxExpr(re, "namespace"),
			`sum by (namespace) (max by (namespace, cluster, managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{namespace=~"inst-a|inst-b"}))`,
		},
		{
			"instance scalar",
			p.instanceScalarExpr("hypershell_users_registered_total", re),
			`max by (namespace) (hypershell_users_registered_total{namespace=~"inst-a|inst-b"})`,
		},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, tt.got, tt.want)
		}
	}
}

// replicaSeries is the GTW-ATTR-04.02 fixture: two API-server replicas of one
// instance, each exporting active sandboxes 3 and 1 for two gateways on spoke0 and
// 1 for one gateway on spoke1, plus 42 registered users and 7 Running gateways on
// spoke0.
func replicaSeries() []fakeSeries {
	var all []fakeSeries
	add := func(s fakeSeries) { all = append(all, replicas(s, "api-a", "api-b")...) }
	sbx := "hypershell_gateways_active_sandboxes_total"
	add(newFakeSeries(sbx, sampleAt(1, 3), "namespace", "inst-a", "cluster", "hub-a", "managed_cluster", "spoke0", "gateway_namespace", "openshell-aaaa"))
	add(newFakeSeries(sbx, sampleAt(1, 1), "namespace", "inst-a", "cluster", "hub-a", "managed_cluster", "spoke0", "gateway_namespace", "openshell-bbbb"))
	add(newFakeSeries(sbx, sampleAt(1, 1), "namespace", "inst-a", "cluster", "hub-a", "managed_cluster", "spoke1", "gateway_namespace", "openshell-cccc"))
	add(newFakeSeries("hypershell_users_registered_total", sampleAt(1, 42), "namespace", "inst-a"))
	add(newFakeSeries("hypershell_gateways_total", sampleAt(1, 7), "namespace", "inst-a", "managed_cluster", "spoke0", "phase", "Running"))
	return all
}

func evalScalar(t *testing.T, q string, all []fakeSeries) float64 {
	t.Helper()
	res, err := evalInstant(q, all)
	if err != nil {
		t.Fatalf("evaluate %q: %v", q, err)
	}
	if len(res) != 1 {
		t.Fatalf("evaluate %q: got %d elements, want 1: %+v", q, len(res), res)
	}
	return res[0].value
}

// TestAggregationHelpersAreReplicaSafe evaluates the helper expressions against
// replica copies and asserts the exact results.
// Verifies: GTW-ATTR-04.02, GTW-ATTR-04.03
func TestAggregationHelpersAreReplicaSafe(t *testing.T) {
	p := defaultPrometheus("", nil)
	all := replicaSeries()

	if got := evalScalar(t, p.activeSandboxExpr("inst-a", "namespace"), all); got != 5 {
		t.Errorf("instance active sandboxes = %v, want 5 (not 10: replicas added, not 4: largest gateway only)", got)
	}
	if got := evalScalar(t, p.instanceScalarExpr("hypershell_users_registered_total", "inst-a"), all); got != 42 {
		t.Errorf("registered users = %v, want 42", got)
	}
	if got := evalScalar(t, p.gatewayPhaseExpr("inst-a", "namespace", "phase"), all); got != 7 {
		t.Errorf("Running gateways = %v, want 7", got)
	}
	res, err := evalInstant(p.activeSandboxExpr("inst-a", "namespace", "cluster", "managed_cluster"), all)
	if err != nil {
		t.Fatal(err)
	}
	perMC := map[string]float64{}
	for _, e := range res {
		perMC[e.labels["managed_cluster"]] = e.value
	}
	if perMC["spoke0"] != 4 || perMC["spoke1"] != 1 || len(perMC) != 2 {
		t.Errorf("per managed cluster = %v, want spoke0:4 spoke1:1", perMC)
	}
}

// TestFakeEvaluatorRejectsPreviousForms guards the fake itself: the expressions
// the fleet source used before GTW-ATTR-05 (grouping on a `gateway` label the
// gauge does not have, and plain sums over replica copies) must evaluate to the
// wrong numbers, so the Fleet tests fail if such a form comes back.
func TestFakeEvaluatorRejectsPreviousForms(t *testing.T) {
	all := replicaSeries()
	tests := []struct {
		q    string
		want float64
	}{
		{`sum by (namespace) (max by (cluster,namespace,gateway) (hypershell_gateways_active_sandboxes_total{namespace=~"inst-a"}))`, 3},
		{`sum by (namespace) (max by (cluster,namespace,managed_cluster,gateway) (hypershell_gateways_active_sandboxes_total{namespace=~"inst-a"}))`, 4},
		{`sum by (namespace) (hypershell_gateways_active_sandboxes_total{namespace=~"inst-a"})`, 10},
		{`sum by (namespace) (hypershell_users_registered_total{namespace=~"inst-a"})`, 84},
		{`sum by (namespace,managed_cluster,phase) (hypershell_gateways_total{namespace=~"inst-a"})`, 14},
	}
	for _, tt := range tests {
		if got := evalScalar(t, tt.q, all); got != tt.want {
			t.Errorf("%s = %v, want %v", tt.q, got, tt.want)
		}
	}
}
