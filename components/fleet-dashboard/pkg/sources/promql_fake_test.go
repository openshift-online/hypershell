package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// This file is a test-only PromQL evaluator and fake Prometheus server. It
// evaluates raw fixture series (labels + samples), so a query that groups by the
// wrong labels or adds replica copies yields the wrong number, rather than the
// canned answer a string-matching fake would return.
//
// It understands only the forms the aggregation helpers emit, plus instance
// discovery:
//
//	<agg> by (<labels>) (<expr>)      agg in sum, max, group
//	<metric>{<label><op>"<value>", ...}  op in =, =~, !=
//	<metric>

// fakeSample is one sample of a fixture series.
type fakeSample struct {
	TS int64
	V  float64
}

// fakeSeries is one raw series as an API-server replica exports it.
type fakeSeries struct {
	Metric  string
	Labels  map[string]string
	Samples []fakeSample
}

// series builds a fakeSeries from alternating label name/value pairs.
func newFakeSeries(metric string, samples []fakeSample, kv ...string) fakeSeries {
	l := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		l[kv[i]] = kv[i+1]
	}
	return fakeSeries{Metric: metric, Labels: l, Samples: samples}
}

// at is a single-sample series value at ts.
func sampleAt(ts int64, v float64) []fakeSample { return []fakeSample{{TS: ts, V: v}} }

// replicas returns one copy of s per replica pod, as each API-server replica
// exports a full copy of every series.
func replicas(s fakeSeries, pods ...string) []fakeSeries {
	out := make([]fakeSeries, 0, len(pods))
	for _, pod := range pods {
		l := make(map[string]string, len(s.Labels)+1)
		for k, v := range s.Labels {
			l[k] = v
		}
		l["pod"] = pod
		out = append(out, fakeSeries{Metric: s.Metric, Labels: l, Samples: s.Samples})
	}
	return out
}

// promNode is a parsed query: an aggregation over a child, or a selector.
type promNode struct {
	agg      string // sum, max, group; empty for a selector
	by       []string
	child    *promNode
	metric   string
	matchers []promTestMatcher
}

type promTestMatcher struct {
	label, op, value string
	re               *regexp.Regexp
}

func (m promTestMatcher) matches(labels map[string]string) bool {
	v := labels[m.label]
	switch m.op {
	case "=":
		return v == m.value
	case "!=":
		return v != m.value
	default: // =~
		return m.re.MatchString(v)
	}
}

type promParser struct {
	s   string
	pos int
}

func (p *promParser) skipSpace() {
	for p.pos < len(p.s) && p.s[p.pos] == ' ' {
		p.pos++
	}
}

func (p *promParser) expect(tok string) error {
	p.skipSpace()
	if !strings.HasPrefix(p.s[p.pos:], tok) {
		return fmt.Errorf("expected %q at %d in %q", tok, p.pos, p.s)
	}
	p.pos += len(tok)
	return nil
}

func (p *promParser) ident() string {
	p.skipSpace()
	start := p.pos
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == '_' || c == ':' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			p.pos++
			continue
		}
		break
	}
	return p.s[start:p.pos]
}

// parsePromQuery parses the supported subset; any other query is an error.
func parsePromQuery(q string) (*promNode, error) {
	p := &promParser{s: q}
	n, err := p.expr()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos != len(p.s) {
		return nil, fmt.Errorf("trailing input at %d in %q", p.pos, q)
	}
	return n, nil
}

func (p *promParser) expr() (*promNode, error) {
	name := p.ident()
	if name == "" {
		return nil, fmt.Errorf("expected identifier at %d in %q", p.pos, p.s)
	}
	p.skipSpace()
	if name == "sum" || name == "max" || name == "group" {
		if err := p.expect("by"); err != nil {
			return nil, err
		}
		if err := p.expect("("); err != nil {
			return nil, err
		}
		var by []string
		for {
			l := p.ident()
			if l == "" {
				return nil, fmt.Errorf("expected label at %d in %q", p.pos, p.s)
			}
			by = append(by, l)
			p.skipSpace()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
				continue
			}
			break
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
		if err := p.expect("("); err != nil {
			return nil, err
		}
		child, err := p.expr()
		if err != nil {
			return nil, err
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
		return &promNode{agg: name, by: by, child: child}, nil
	}
	n := &promNode{metric: name}
	if p.pos < len(p.s) && p.s[p.pos] == '{' {
		p.pos++
		for {
			p.skipSpace()
			if p.pos < len(p.s) && p.s[p.pos] == '}' {
				p.pos++
				break
			}
			label := p.ident()
			if label == "" {
				return nil, fmt.Errorf("expected matcher label at %d in %q", p.pos, p.s)
			}
			var op string
			switch {
			case strings.HasPrefix(p.s[p.pos:], "=~"):
				op = "=~"
			case strings.HasPrefix(p.s[p.pos:], "!="):
				op = "!="
			case strings.HasPrefix(p.s[p.pos:], "="):
				op = "="
			default:
				return nil, fmt.Errorf("unsupported matcher operator at %d in %q", p.pos, p.s)
			}
			p.pos += len(op)
			end := p.pos + 1
			for end < len(p.s) && p.s[end] != '"' {
				if p.s[end] == '\\' {
					end++
				}
				end++
			}
			if p.pos >= len(p.s) || p.s[p.pos] != '"' || end >= len(p.s) {
				return nil, fmt.Errorf("expected quoted value at %d in %q", p.pos, p.s)
			}
			val, err := strconv.Unquote(p.s[p.pos : end+1])
			if err != nil {
				return nil, fmt.Errorf("unquote matcher value: %w", err)
			}
			p.pos = end + 1
			m := promTestMatcher{label: label, op: op, value: val}
			if op == "=~" {
				// PromQL regex matchers are fully anchored.
				if m.re, err = regexp.Compile("^(?:" + val + ")$"); err != nil {
					return nil, fmt.Errorf("compile matcher regex: %w", err)
				}
			}
			n.matchers = append(n.matchers, m)
			p.skipSpace()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
			}
		}
	}
	return n, nil
}

// promVecElem is one element of an evaluated instant vector.
type promVecElem struct {
	labels map[string]string
	value  float64
}

// evalAt evaluates n over the fixture at timestamp ts; a series without a sample
// at ts is absent from the selector result.
func evalAt(n *promNode, all []fakeSeries, ts int64) []promVecElem {
	if n.agg == "" {
		var out []promVecElem
	series:
		for _, s := range all {
			if s.Metric != n.metric {
				continue
			}
			for _, m := range n.matchers {
				if !m.matches(s.Labels) {
					continue series
				}
			}
			for _, smp := range s.Samples {
				if smp.TS == ts {
					out = append(out, promVecElem{labels: s.Labels, value: smp.V})
					break
				}
			}
		}
		return out
	}
	in := evalAt(n.child, all, ts)
	groups := map[string]*promVecElem{}
	var order []string
	for _, e := range in {
		key := make([]string, 0, len(n.by))
		labels := map[string]string{}
		for _, l := range n.by {
			if v := e.labels[l]; v != "" {
				labels[l] = v
			}
			key = append(key, l+"="+e.labels[l])
		}
		k := strings.Join(key, "\x00")
		g, ok := groups[k]
		if !ok {
			g = &promVecElem{labels: labels, value: e.value}
			if n.agg == "group" {
				g.value = 1
			}
			groups[k] = g
			order = append(order, k)
			continue
		}
		switch n.agg {
		case "sum":
			g.value += e.value
		case "max":
			if e.value > g.value {
				g.value = e.value
			}
		}
	}
	out := make([]promVecElem, 0, len(order))
	for _, k := range order {
		out = append(out, *groups[k])
	}
	return out
}

// fixtureTimestamps returns every sample timestamp in the fixture, ascending.
func fixtureTimestamps(all []fakeSeries) []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, s := range all {
		for _, smp := range s.Samples {
			if !seen[smp.TS] {
				seen[smp.TS] = true
				out = append(out, smp.TS)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// evalInstant evaluates q at the latest fixture timestamp.
func evalInstant(q string, all []fakeSeries) ([]promVecElem, error) {
	n, err := parsePromQuery(q)
	if err != nil {
		return nil, err
	}
	tss := fixtureTimestamps(all)
	if len(tss) == 0 {
		return nil, nil
	}
	return evalAt(n, all, tss[len(tss)-1]), nil
}

// fakePrometheus serves /api/v1/query and /api/v1/query_range by evaluating each
// query over the fixture. A range query is evaluated at every fixture timestamp
// (the requested window is ignored). Rate and histogram queries, which the fleet
// source issues for unrelated panels, return an empty vector; any other query the
// evaluator cannot parse is recorded so the test fails.
type fakePrometheus struct {
	srv *httptest.Server

	mu          sync.Mutex
	unsupported []string
}

func newFakePrometheus(t *testing.T, all []fakeSeries) *fakePrometheus {
	t.Helper()
	fp := &fakePrometheus{}
	fp.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query().Get("query")
		isRange := r.URL.Path == "/api/v1/query_range"
		resultType := "vector"
		if isRange {
			resultType = "matrix"
		}
		writeResult := func(result []map[string]any) {
			body := map[string]any{"status": "success", "data": map[string]any{"resultType": resultType, "result": result}}
			if err := json.NewEncoder(w).Encode(body); err != nil {
				t.Errorf("encode fake response: %v", err)
			}
		}
		n, err := parsePromQuery(q)
		if err != nil {
			if !strings.Contains(q, "rate(") && !strings.Contains(q, "histogram_quantile") {
				fp.mu.Lock()
				fp.unsupported = append(fp.unsupported, q)
				fp.mu.Unlock()
			}
			writeResult([]map[string]any{})
			return
		}
		tss := fixtureTimestamps(all)
		result := []map[string]any{}
		if !isRange {
			if len(tss) > 0 {
				ts := tss[len(tss)-1]
				for _, e := range evalAt(n, all, ts) {
					result = append(result, map[string]any{
						"metric": e.labels,
						"value":  []any{ts, strconv.FormatFloat(e.value, 'f', -1, 64)},
					})
				}
			}
			writeResult(result)
			return
		}
		type rangeSeries struct {
			labels map[string]string
			values [][]any
		}
		byKey := map[string]*rangeSeries{}
		var order []string
		for _, ts := range tss {
			for _, e := range evalAt(n, all, ts) {
				k := labelKey(e.labels)
				rs, ok := byKey[k]
				if !ok {
					rs = &rangeSeries{labels: e.labels}
					byKey[k] = rs
					order = append(order, k)
				}
				rs.values = append(rs.values, []any{ts, strconv.FormatFloat(e.value, 'f', -1, 64)})
			}
		}
		for _, k := range order {
			result = append(result, map[string]any{"metric": byKey[k].labels, "values": byKey[k].values})
		}
		writeResult(result)
	}))
	t.Cleanup(fp.srv.Close)
	t.Cleanup(func() {
		fp.mu.Lock()
		defer fp.mu.Unlock()
		for _, q := range fp.unsupported {
			t.Errorf("fake Prometheus cannot evaluate query %q", q)
		}
	})
	return fp
}

func labelKey(l map[string]string) string {
	keys := make([]string, 0, len(l))
	for k := range l {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+l[k])
	}
	return strings.Join(parts, ",")
}

// defaultPrometheus is a Prometheus source with the config defaults for every
// metric and label name, pointed at base.
func defaultPrometheus(base string, client *http.Client) *Prometheus {
	return &Prometheus{
		base:                base,
		metric:              "hypershell_gateways_total",
		instLabel:           "namespace",
		sandboxMetric:       "hypershell_gateways_active_sandboxes_total",
		clusterLabel:        "cluster",
		managedClusterLabel: "managed_cluster",
		sandboxGatewayLabel: "gateway_namespace",
		userMetric:          "hypershell_users_registered_total",
		userLoginsMetric:    "hypershell_users_unique_logins_last_7_days_total",
		client:              client,
		logger:              slog.Default(),
	}
}

// fleetFrom runs Fleet against a fake Prometheus holding all and returns the
// snapshot.
func fleetFrom(t *testing.T, all []fakeSeries) map[string]InstanceFleet {
	t.Helper()
	fp := newFakePrometheus(t, all)
	out, err := defaultPrometheus(fp.srv.URL, fp.srv.Client()).Fleet(context.Background())
	if err != nil {
		t.Fatalf("Fleet: %v", err)
	}
	fleet, ok := out.(map[string]InstanceFleet)
	if !ok {
		t.Fatalf("Fleet returned %T, want map[string]InstanceFleet", out)
	}
	return fleet
}
