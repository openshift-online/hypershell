package sources

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"testing"
	"time"
)

// TestSampleValue covers the Prometheus value parser, including the non-finite
// guard: PromQL can emit NaN (0/0, empty histogram_quantile) and +/-Inf (x/0),
// none of which encoding/json can marshal. Those must collapse to 0 so a single
// bad sub-query never blanks the whole /api/fleet payload.
func TestSampleValue(t *testing.T) {
	tests := []struct {
		name string
		in   []any
		want float64
	}{
		{"normal", []any{1.0, "233.5"}, 233.5},
		{"zero", []any{1.0, "0"}, 0},
		{"nan", []any{1.0, "NaN"}, 0},
		{"posinf", []any{1.0, "+Inf"}, 0},
		{"neginf", []any{1.0, "-Inf"}, 0},
		{"too short", []any{1.0}, 0},
		{"non-string value", []any{1.0, 2.0}, 0},
		{"unparseable", []any{1.0, "abc"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sampleValue(tt.in)
			if math.IsNaN(got) || math.IsInf(got, 0) {
				t.Fatalf("sampleValue returned non-finite %v for %q", got, tt.name)
			}
			if got != tt.want {
				t.Errorf("sampleValue(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

// TestQueryRange covers the range-query helper that feeds the per-instance gateway
// sparkline: it must hit /api/v1/query_range, format the step as whole seconds
// (clamped to >=1s), and return the per-series Values time-series intact so the
// caller can map each sample through sampleValue.
func TestQueryRange(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[` +
			`{"metric":{"namespace":"inst-a"},"values":[[1,"2"],[2,"NaN"],[3,"5"]]}` +
			`]}}`))
	}))
	defer srv.Close()

	p := &Prometheus{
		base:      srv.URL,
		instLabel: "namespace",
		client:    srv.Client(),
		logger:    slog.Default(),
	}

	end := time.Unix(1000, 0)
	start := end.Add(-15 * time.Minute)
	res, err := p.queryRange(context.Background(), "up", start, end, 90*time.Second)
	if err != nil {
		t.Fatalf("queryRange: %v", err)
	}
	if gotPath != "/api/v1/query_range" {
		t.Errorf("path = %q, want /api/v1/query_range", gotPath)
	}
	if gotQuery.Get("step") != "90s" {
		t.Errorf("step = %q, want 90s", gotQuery.Get("step"))
	}
	if gotQuery.Get("start") != "100" || gotQuery.Get("end") != "1000" {
		t.Errorf("start/end = %q/%q, want 100/1000", gotQuery.Get("start"), gotQuery.Get("end"))
	}
	if len(res) != 1 {
		t.Fatalf("got %d series, want 1", len(res))
	}
	if res[0].Metric["namespace"] != "inst-a" {
		t.Errorf("series label = %q, want inst-a", res[0].Metric["namespace"])
	}
	// The NaN sample must collapse to 0 via sampleValue (non-finite guard).
	want := []float64{2, 0, 5}
	if len(res[0].Values) != len(want) {
		t.Fatalf("got %d samples, want %d", len(res[0].Values), len(want))
	}
	for i, v := range res[0].Values {
		if got := sampleValue(v); got != want[i] {
			t.Errorf("sample[%d] = %v, want %v", i, got, want[i])
		}
	}
}

// Fleet tests below answer every query through the evaluating fake Prometheus
// (promql_fake_test.go): fixtures hold raw series with two API-server replica
// copies each, and the fake computes each query over them, so a wrong grouping or
// a plain sum over replica copies changes the asserted numbers.

const (
	gwMetric  = "hypershell_gateways_total"
	sbxMetric = "hypershell_gateways_active_sandboxes_total"
	usrMetric = "hypershell_users_registered_total"
	lgnMetric = "hypershell_users_unique_logins_last_7_days_total"
	mcMetric  = "hypershell_managed_clusters_total"
)

// twoReplicas expands each series into the copies exported by two API-server
// replicas.
func twoReplicas(in ...fakeSeries) []fakeSeries {
	var out []fakeSeries
	for _, s := range in {
		out = append(out, replicas(s, "api-a", "api-b")...)
	}
	return out
}

// steps is a series with one sample per (ts, value) pair.
func sampleSteps(kv ...float64) []fakeSample {
	var out []fakeSample
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, fakeSample{TS: int64(kv[i]), V: kv[i+1]})
	}
	return out
}

// TestFleetSandboxesByCluster covers the sandbox sub-query: every gateway on a
// managed cluster adds into that cluster's row, the per-instance total is the sum
// of the rows, and the rows are ordered busiest-first (ties by name). Attribution
// is by managed_cluster, not the scrape-injected hub cluster all rows share.
func TestFleetSandboxesByCluster(t *testing.T) {
	sbx := func(mc, gw string, v float64) fakeSeries {
		return newFakeSeries(sbxMetric, sampleAt(1, v), "namespace", "inst-a", "cluster", "c1", "managed_cluster", mc, "gateway_namespace", gw)
	}
	fleet := fleetFrom(t, twoReplicas(
		newFakeSeries(gwMetric, sampleAt(1, 1), "namespace", "inst-a", "managed_cluster", "spoke1", "phase", "Running"),
		sbx("spoke1", "gw-1", 2), sbx("spoke1", "gw-2", 1),
		sbx("spoke-tie", "gw-3", 3),
		sbx("spoke2", "gw-4", 4), sbx("spoke2", "gw-5", 3),
	))
	f, ok := fleet["inst-a"]
	if !ok {
		t.Fatalf("no inst-a in fleet: %+v", fleet)
	}
	if f.Sandboxes != 13 {
		t.Errorf("Sandboxes total = %d, want 13", f.Sandboxes)
	}
	want := []SandboxClusterCount{
		{Cluster: "c1", ManagedCluster: "spoke2", Count: 7},
		{Cluster: "c1", ManagedCluster: "spoke-tie", Count: 3},
		{Cluster: "c1", ManagedCluster: "spoke1", Count: 3},
	}
	if len(f.SandboxesByCluster) != len(want) {
		t.Fatalf("SandboxesByCluster = %+v, want %+v", f.SandboxesByCluster, want)
	}
	for i, w := range want {
		if f.SandboxesByCluster[i] != w {
			t.Errorf("SandboxesByCluster[%d] = %+v, want %+v", i, f.SandboxesByCluster[i], w)
		}
	}
}

// TestFleetGatewaysByCluster covers per-spoke gateway attribution: the gateway
// phase gauge is grouped by the application-emitted managed_cluster label, folded
// into per-spoke phase maps (busiest-first, ties by name), while the per-instance
// phase totals are preserved.
func TestFleetGatewaysByCluster(t *testing.T) {
	gw := func(mc, phase string, v float64) fakeSeries {
		return newFakeSeries(gwMetric, sampleAt(1, v), "namespace", "inst-a", "cluster", "c1", "managed_cluster", mc, "phase", phase)
	}
	// spoke0: 2 Running; spoke1: 1 Running + 1 Failed (equal totals -> name
	// tie-break puts spoke0 first).
	fleet := fleetFrom(t, twoReplicas(gw("spoke0", "Running", 2), gw("spoke1", "Running", 1), gw("spoke1", "Failed", 1)))
	f, ok := fleet["inst-a"]
	if !ok {
		t.Fatalf("no inst-a in fleet: %+v", fleet)
	}
	if f.GatewaysTotal != 4 {
		t.Errorf("GatewaysTotal = %d, want 4", f.GatewaysTotal)
	}
	if f.Gateways["running"] != 3 || f.Gateways["failed"] != 1 {
		t.Errorf("Gateways = %+v, want running:3 failed:1", f.Gateways)
	}
	if len(f.GatewaysByCluster) != 2 {
		t.Fatalf("GatewaysByCluster = %+v, want 2 rows", f.GatewaysByCluster)
	}
	if r := f.GatewaysByCluster[0]; r.ManagedCluster != "spoke0" || r.Total != 2 || r.Gateways["running"] != 2 {
		t.Errorf("row[0] = %+v, want spoke0 total2 running2", r)
	}
	if r := f.GatewaysByCluster[1]; r.ManagedCluster != "spoke1" || r.Total != 2 || r.Gateways["running"] != 1 || r.Gateways["failed"] != 1 {
		t.Errorf("row[1] = %+v, want spoke1 total2 running1 failed1", r)
	}
}

// TestFleetUsers covers the instance scalars: registered users, 7-day unique
// logins and managed clusters fold into the instance record once, not once per
// replica copy.
func TestFleetUsers(t *testing.T) {
	fleet := fleetFrom(t, twoReplicas(
		newFakeSeries(gwMetric, sampleAt(1, 1), "namespace", "inst-a", "managed_cluster", "spoke0", "phase", "Running"),
		newFakeSeries(usrMetric, sampleAt(1, 31), "namespace", "inst-a"),
		newFakeSeries(lgnMetric, sampleAt(1, 8), "namespace", "inst-a"),
		newFakeSeries(mcMetric, sampleAt(1, 2), "namespace", "inst-a"),
	))
	f, ok := fleet["inst-a"]
	if !ok {
		t.Fatalf("no inst-a in fleet: %+v", fleet)
	}
	if f.Users != 31 {
		t.Errorf("Users = %v, want 31", f.Users)
	}
	if f.Logins != 8 {
		t.Errorf("Logins = %v, want 8", f.Logins)
	}
	if f.ManagedCluster != 2 {
		t.Errorf("ManagedCluster = %v, want 2", f.ManagedCluster)
	}
}

// TestFleetHistoryShared covers the unified history block: the four range series
// (gateway phase mix, sandbox total, users, logins) must land on ONE sorted per-
// instance timestamp axis (HistoryTimes) with every array index-aligned to it, so
// HistoryTimes[i] indexes the same moment in all of them. The gateway phases stack
// per timestamp; a phase absent at a step contributes zero.
func TestFleetHistoryShared(t *testing.T) {
	fleet := fleetFrom(t, twoReplicas(
		newFakeSeries(gwMetric, sampleSteps(100, 5, 200, 6), "namespace", "inst-a", "managed_cluster", "spoke0", "phase", "Running"),
		newFakeSeries(gwMetric, sampleSteps(100, 1), "namespace", "inst-a", "managed_cluster", "spoke0", "phase", "Failed"),
		newFakeSeries(sbxMetric, sampleSteps(100, 2, 200, 3), "namespace", "inst-a", "cluster", "c1", "managed_cluster", "spoke0", "gateway_namespace", "gw-a"),
		newFakeSeries(usrMetric, sampleSteps(100, 7, 200, 8), "namespace", "inst-a"),
		newFakeSeries(lgnMetric, sampleSteps(100, 4, 200, 5), "namespace", "inst-a"),
	))
	f := fleet["inst-a"]

	if got := f.HistoryTimes; len(got) != 2 || got[0] != 100 || got[1] != 200 {
		t.Fatalf("HistoryTimes = %v, want [100 200]", got)
	}
	wantGW := []GatewayHistorySample{{Running: 5, Failed: 1}, {Running: 6}}
	if len(f.GatewayHistory) != len(wantGW) {
		t.Fatalf("GatewayHistory = %+v, want %+v", f.GatewayHistory, wantGW)
	}
	for i, w := range wantGW {
		if f.GatewayHistory[i] != w {
			t.Errorf("GatewayHistory[%d] = %+v, want %+v", i, f.GatewayHistory[i], w)
		}
	}
	if want := []float64{2, 3}; !floatsEqual(f.SandboxHistory, want) {
		t.Errorf("SandboxHistory = %v, want %v", f.SandboxHistory, want)
	}
	if want := []float64{7, 8}; !floatsEqual(f.UserHistory, want) {
		t.Errorf("UserHistory = %v, want %v", f.UserHistory, want)
	}
	if want := []float64{4, 5}; !floatsEqual(f.LoginsHistory, want) {
		t.Errorf("LoginsHistory = %v, want %v", f.LoginsHistory, want)
	}
}

// TestFleetHistoryByCluster covers the per-managed-cluster history decomposition: the
// gateway-phase and sandbox range series grouped by managed_cluster must land on the
// SAME per-instance timestamp axis as the totals (zero-filling a cluster's missing
// samples), in stable managed-cluster order, so a spoke can be drawn on its own node
// card and the rest rolled into the hub's. Summing the rows recovers the totals.
func TestFleetHistoryByCluster(t *testing.T) {
	sbx := func(mc, gw string, s []fakeSample) fakeSeries {
		return newFakeSeries(sbxMetric, s, "namespace", "inst-a", "cluster", "c1", "managed_cluster", mc, "gateway_namespace", gw)
	}
	fleet := fleetFrom(t, twoReplicas(
		// spoke0 runs four Running gateways at both steps; spoke1 one then two Running
		// plus a Failed one at the first step only.
		newFakeSeries(gwMetric, sampleSteps(100, 4, 200, 4), "namespace", "inst-a", "managed_cluster", "spoke0", "phase", "Running"),
		newFakeSeries(gwMetric, sampleSteps(100, 1, 200, 2), "namespace", "inst-a", "managed_cluster", "spoke1", "phase", "Running"),
		newFakeSeries(gwMetric, sampleSteps(100, 1), "namespace", "inst-a", "managed_cluster", "spoke1", "phase", "Failed"),
		// spoke0 has two gateways; spoke1 has NO sandbox sample at ts 100, so it must
		// zero-fill, not drop a column.
		sbx("spoke0", "gw-a", sampleSteps(100, 1, 200, 1)),
		sbx("spoke0", "gw-b", sampleSteps(100, 1, 200, 1)),
		sbx("spoke1", "gw-c", sampleSteps(200, 1)),
	))
	f := fleet["inst-a"]

	if got := f.HistoryTimes; len(got) != 2 || got[0] != 100 || got[1] != 200 {
		t.Fatalf("HistoryTimes = %v, want [100 200]", got)
	}
	if len(f.HistoryByCluster) != 2 {
		t.Fatalf("HistoryByCluster = %+v, want 2 rows", f.HistoryByCluster)
	}
	if f.HistoryByCluster[0].ManagedCluster != "spoke0" || f.HistoryByCluster[1].ManagedCluster != "spoke1" {
		t.Fatalf("HistoryByCluster order = [%q %q], want [spoke0 spoke1]",
			f.HistoryByCluster[0].ManagedCluster, f.HistoryByCluster[1].ManagedCluster)
	}
	s0, s1 := f.HistoryByCluster[0], f.HistoryByCluster[1]

	wantG0 := []GatewayHistorySample{{Running: 4}, {Running: 4}}
	for i, want := range wantG0 {
		if s0.GatewayHistory[i] != want {
			t.Errorf("spoke0 GatewayHistory[%d] = %+v, want %+v", i, s0.GatewayHistory[i], want)
		}
	}
	wantG1 := []GatewayHistorySample{{Running: 1, Failed: 1}, {Running: 2}}
	for i, want := range wantG1 {
		if s1.GatewayHistory[i] != want {
			t.Errorf("spoke1 GatewayHistory[%d] = %+v, want %+v", i, s1.GatewayHistory[i], want)
		}
	}
	if want := []float64{2, 2}; !floatsEqual(s0.SandboxHistory, want) {
		t.Errorf("spoke0 SandboxHistory = %v, want %v", s0.SandboxHistory, want)
	}
	if want := []float64{0, 1}; !floatsEqual(s1.SandboxHistory, want) {
		t.Errorf("spoke1 SandboxHistory = %v, want %v", s1.SandboxHistory, want)
	}
	if want := []float64{2, 3}; !floatsEqual(f.SandboxHistory, want) {
		t.Errorf("SandboxHistory total = %v, want %v", f.SandboxHistory, want)
	}
	wantGW := []GatewayHistorySample{{Running: 5, Failed: 1}, {Running: 6}}
	for i, want := range wantGW {
		if i >= len(f.GatewayHistory) || f.GatewayHistory[i] != want {
			t.Errorf("GatewayHistory = %+v, want %+v", f.GatewayHistory, wantGW)
			break
		}
	}
}

// attributionSeries is the GTW-ATTR-05.03/05.04 fixture: two API-server replica
// copies of every series. Instance inst-a has gateways openshell-aaaa (3 active
// sandboxes) and openshell-bbbb (1) on spoke0 and openshell-cccc (1) on spoke1 at
// the latest step (2, 1 and 0 one step earlier), 42 registered users, 10 logins,
// 2 managed clusters, and 7 Running gateways on spoke0 plus 1 on spoke1. Instance
// inst-b reuses the spoke and gateway names, so merging across instances changes
// the inst-a numbers.
func attributionSeries() []fakeSeries {
	sbx := func(inst, mc, gw string, s []fakeSample) fakeSeries {
		return newFakeSeries(sbxMetric, s, "namespace", inst, "cluster", "hub-"+inst, "managed_cluster", mc, "gateway_namespace", gw)
	}
	gw := func(inst, mc, phase string, s []fakeSample) fakeSeries {
		return newFakeSeries(gwMetric, s, "namespace", inst, "cluster", "hub-"+inst, "managed_cluster", mc, "phase", phase)
	}
	return twoReplicas(
		sbx("inst-a", "spoke0", "openshell-aaaa", sampleSteps(100, 2, 200, 3)),
		sbx("inst-a", "spoke0", "openshell-bbbb", sampleSteps(100, 1, 200, 1)),
		sbx("inst-a", "spoke1", "openshell-cccc", sampleSteps(100, 0, 200, 1)),
		sbx("inst-b", "spoke0", "openshell-aaaa", sampleSteps(100, 2, 200, 2)),
		gw("inst-a", "spoke0", "Running", sampleSteps(100, 6, 200, 7)),
		gw("inst-a", "spoke0", "Failed", sampleSteps(100, 0, 200, 0)),
		gw("inst-a", "spoke1", "Running", sampleSteps(100, 1, 200, 1)),
		gw("inst-b", "spoke0", "Running", sampleSteps(100, 2, 200, 2)),
		newFakeSeries(usrMetric, sampleSteps(100, 40, 200, 42), "namespace", "inst-a"),
		newFakeSeries(lgnMetric, sampleSteps(100, 9, 200, 10), "namespace", "inst-a"),
		newFakeSeries(mcMetric, sampleSteps(100, 2, 200, 2), "namespace", "inst-a"),
		newFakeSeries(usrMetric, sampleSteps(100, 5, 200, 5), "namespace", "inst-b"),
	)
}

// TestFleetNodeCardsAddEveryGateway checks that each node card adds every gateway
// on its managed cluster and that the instance total and history equal the sum of
// the node cards.
// Verifies: GTW-ATTR-05.03
func TestFleetNodeCardsAddEveryGateway(t *testing.T) {
	fleet := fleetFrom(t, attributionSeries())
	f := fleet["inst-a"]

	want := []SandboxClusterCount{
		{Cluster: "hub-inst-a", ManagedCluster: "spoke0", Count: 4},
		{Cluster: "hub-inst-a", ManagedCluster: "spoke1", Count: 1},
	}
	if len(f.SandboxesByCluster) != len(want) {
		t.Fatalf("SandboxesByCluster = %+v, want %+v", f.SandboxesByCluster, want)
	}
	for i, w := range want {
		if f.SandboxesByCluster[i] != w {
			t.Errorf("SandboxesByCluster[%d] = %+v, want %+v", i, f.SandboxesByCluster[i], w)
		}
	}
	if f.Sandboxes != 5 {
		t.Errorf("Sandboxes = %d, want 5", f.Sandboxes)
	}
	if want := []float64{3, 5}; !floatsEqual(f.SandboxHistory, want) {
		t.Errorf("SandboxHistory = %v, want %v (latest point 5)", f.SandboxHistory, want)
	}
	if len(f.HistoryByCluster) != 2 {
		t.Fatalf("HistoryByCluster = %+v, want 2 rows", f.HistoryByCluster)
	}
	if want := []float64{3, 4}; !floatsEqual(f.HistoryByCluster[0].SandboxHistory, want) {
		t.Errorf("spoke0 SandboxHistory = %v, want %v", f.HistoryByCluster[0].SandboxHistory, want)
	}
	if want := []float64{0, 1}; !floatsEqual(f.HistoryByCluster[1].SandboxHistory, want) {
		t.Errorf("spoke1 SandboxHistory = %v, want %v", f.HistoryByCluster[1].SandboxHistory, want)
	}
	if b := fleet["inst-b"]; b.Sandboxes != 2 || len(b.SandboxesByCluster) != 1 {
		t.Errorf("inst-b Sandboxes = %d rows %+v, want 2 in one row", b.Sandboxes, b.SandboxesByCluster)
	}
}

// TestFleetScalarsAndPhasesNotDoubled checks that instance scalars and phase
// counts are not multiplied by the replica count.
// Verifies: GTW-ATTR-05.04
func TestFleetScalarsAndPhasesNotDoubled(t *testing.T) {
	fleet := fleetFrom(t, attributionSeries())
	f := fleet["inst-a"]

	if f.Users != 42 {
		t.Errorf("Users = %v, want 42", f.Users)
	}
	if f.Logins != 10 {
		t.Errorf("Logins = %v, want 10", f.Logins)
	}
	if f.ManagedCluster != 2 {
		t.Errorf("ManagedCluster = %v, want 2", f.ManagedCluster)
	}
	if want := []float64{40, 42}; !floatsEqual(f.UserHistory, want) {
		t.Errorf("UserHistory = %v, want %v", f.UserHistory, want)
	}
	if want := []float64{9, 10}; !floatsEqual(f.LoginsHistory, want) {
		t.Errorf("LoginsHistory = %v, want %v", f.LoginsHistory, want)
	}
	if f.Gateways["running"] != 8 || f.GatewaysTotal != 8 {
		t.Errorf("Gateways = %+v total %d, want running:8 total 8", f.Gateways, f.GatewaysTotal)
	}
	byMC := map[string]ClusterGatewayCount{}
	for _, r := range f.GatewaysByCluster {
		byMC[r.ManagedCluster] = r
	}
	if r := byMC["spoke0"]; r.Gateways["running"] != 7 || r.Total != 7 {
		t.Errorf("spoke0 gateways = %+v, want running:7 total 7", r)
	}
	if r := byMC["spoke1"]; r.Gateways["running"] != 1 || r.Total != 1 {
		t.Errorf("spoke1 gateways = %+v, want running:1 total 1", r)
	}
	if want := []GatewayHistorySample{{Running: 7}, {Running: 8}}; len(f.GatewayHistory) != 2 ||
		f.GatewayHistory[0] != want[0] || f.GatewayHistory[1] != want[1] {
		t.Errorf("GatewayHistory = %+v, want %+v", f.GatewayHistory, want)
	}
	if len(f.HistoryByCluster) == 0 || f.HistoryByCluster[0].ManagedCluster != "spoke0" ||
		f.HistoryByCluster[0].GatewayHistory[1] != (GatewayHistorySample{Running: 7}) {
		t.Errorf("spoke0 history = %+v, want latest Running 7", f.HistoryByCluster)
	}
	if b := fleet["inst-b"]; b.Users != 5 || b.Gateways["running"] != 2 {
		t.Errorf("inst-b Users = %v running = %d, want 5 and 2", b.Users, b.Gateways["running"])
	}
}

// sharedSandboxFixturePath is the active-sandbox fixture shared with the
// web-console BFF tests (gateway-metrics-dashboard.spec.md OBS-GMD-10), relative
// to this package directory.
const sharedSandboxFixturePath = "../../../../tests/fixtures/metrics/active-sandbox-replicas.json"

type sharedSandboxFixture struct {
	Metric string `json:"metric"`
	Series []struct {
		Labels map[string]string `json:"labels"`
		Value  float64           `json:"value"`
	} `json:"series"`
	Expected map[string]struct {
		Total             float64            `json:"total"`
		PerManagedCluster map[string]float64 `json:"per_managed_cluster"`
	} `json:"expected"`
}

// TestFleetSharedActiveSandboxFixture evaluates the fixture the web-console BFF
// tests also evaluate and asserts the same per-instance active-sandbox totals
// (6 for the instance with two replica copies, 9 for the other). Instance names
// are read from the fixture, not written here (fleet-identity firewall). The
// fixture holds only the sandbox gauge, so one gateway phase series per instance
// is added for instance discovery.
// Verifies: OBS-GMD-10.01, GTW-ATTR-05.03
func TestFleetSharedActiveSandboxFixture(t *testing.T) {
	raw, err := os.ReadFile(sharedSandboxFixturePath)
	if err != nil {
		t.Fatalf("read shared fixture: %v", err)
	}
	var fx sharedSandboxFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("decode shared fixture: %v", err)
	}
	if fx.Metric != sbxMetric {
		t.Fatalf("fixture metric = %q, want %q", fx.Metric, sbxMetric)
	}
	var all []fakeSeries
	discovered := map[string]bool{}
	for _, s := range fx.Series {
		all = append(all, fakeSeries{Metric: fx.Metric, Labels: s.Labels, Samples: sampleAt(1000, s.Value)})
		if inst := s.Labels["namespace"]; !discovered[inst] {
			discovered[inst] = true
			all = append(all, newFakeSeries(gwMetric, sampleAt(1000, 1), "namespace", inst, "managed_cluster", s.Labels["managed_cluster"], "phase", "Running"))
		}
	}

	fleet := fleetFrom(t, all)

	var totals []float64
	for inst, exp := range fx.Expected {
		totals = append(totals, exp.Total)
		f, ok := fleet[inst]
		if !ok {
			t.Errorf("instance %q missing from fleet", inst)
			continue
		}
		if float64(f.Sandboxes) != exp.Total {
			t.Errorf("%s Sandboxes = %d, want %v", inst, f.Sandboxes, exp.Total)
		}
		if n := len(f.SandboxHistory); n == 0 || f.SandboxHistory[n-1] != exp.Total {
			t.Errorf("%s SandboxHistory = %v, want latest %v", inst, f.SandboxHistory, exp.Total)
		}
		got := map[string]float64{}
		for _, r := range f.SandboxesByCluster {
			got[r.ManagedCluster] += float64(r.Count)
		}
		if len(got) != len(exp.PerManagedCluster) {
			t.Errorf("%s SandboxesByCluster = %v, want %v", inst, got, exp.PerManagedCluster)
		}
		for mc, want := range exp.PerManagedCluster {
			if got[mc] != want {
				t.Errorf("%s/%s node card = %v, want %v", inst, mc, got[mc], want)
			}
		}
		for _, ch := range f.HistoryByCluster {
			if n := len(ch.SandboxHistory); n == 0 || ch.SandboxHistory[n-1] != exp.PerManagedCluster[ch.ManagedCluster] {
				t.Errorf("%s/%s SandboxHistory = %v, want latest %v", inst, ch.ManagedCluster, ch.SandboxHistory, exp.PerManagedCluster[ch.ManagedCluster])
			}
		}
	}
	sort.Float64s(totals)
	if want := []float64{6, 9}; !floatsEqual(totals, want) {
		t.Errorf("fixture instance totals = %v, want %v (OBS-GMD-10.01)", totals, want)
	}
}

func floatsEqual(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestQueryRangeStepFloor ensures a sub-second step is clamped to 1s so Prometheus
// never receives a "0s" step (which it rejects).
func TestQueryRangeStepFloor(t *testing.T) {
	var gotStep string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotStep = r.URL.Query().Get("step")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`))
	}))
	defer srv.Close()

	p := &Prometheus{base: srv.URL, client: srv.Client(), logger: slog.Default()}
	if _, err := p.queryRange(context.Background(), "up", time.Unix(0, 0), time.Unix(1, 0), 100*time.Millisecond); err != nil {
		t.Fatalf("queryRange: %v", err)
	}
	if gotStep != "1s" {
		t.Errorf("step = %q, want 1s (floored)", gotStep)
	}
}
