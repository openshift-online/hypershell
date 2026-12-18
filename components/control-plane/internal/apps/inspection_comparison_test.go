package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Verifies: OSG-SVCX-31.04
func TestShadowComparisonDiagnostics(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	i := &activeConfirmer{}
	p := &core.Pod{ObjectMeta: meta.ObjectMeta{Name: "envoy"}}
	good := replicaResult{state: EnvoyState{Client: true, Routes: map[string]bool{"private-host": true}, Upstreams: map[string]bool{"private-cluster": true}}}
	// Equal totals, different members. A later match cannot suppress a
	// failed comparison, or be hidden by an earlier rate-limited success.
	other := replicaResult{state: EnvoyState{Client: false, Routes: map[string]bool{"other-host": true}, Upstreams: map[string]bool{"other-cluster": true}}}
	report := func(a, b replicaResult) {
		i.reportComparison(t.Context(), p, a, b, 42*time.Millisecond, 9*time.Millisecond)
	}
	report(good, good)
	report(good, good)
	report(good, other)
	report(good, other)
	report(good, good)
	report(good, replicaResult{err: errors.New("sensitive-response")})
	report(good, good)
	report(other, other)
	for _, forbidden := range []string{"private-host", "other-host", "private-cluster", "other-cluster", "sensitive-response"} {
		if strings.Contains(logs.String(), forbidden) {
			t.Fatal("shadow diagnostic exposed sensitive data")
		}
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	expected := []string{"match", "mismatch", "mismatch", "match", "error", "match", "match"}
	if len(lines) != len(expected) {
		t.Fatalf("got %d comparison events, want %d", len(lines), len(expected))
	}
	for n, line := range lines {
		var fields map[string]any
		if json.Unmarshal([]byte(line), &fields) != nil || fields["event"] != "envoy_shadow_"+expected[n] || fields["replica"] != "envoy" {
			t.Fatalf("wrong event at index %d", n)
		}
		switch expected[n] {
		case "mismatch":
			for _, key := range []string{"legacy_only_routes", "verifier_only_routes", "legacy_only_upstreams", "verifier_only_upstreams"} {
				if fields[key] != float64(1) {
					t.Errorf("incorrect difference count for %s", key)
				}
			}
			if fields["legacy_client"] != true || fields["verifier_client"] != false || fields["legacy_ms"] != float64(42) || fields["verifier_ms"] != float64(9) {
				t.Error("incorrect enforcement or timing evidence")
			}
		case "error":
			if fields["legacy_failed"] != false || fields["verifier_failed"] != true {
				t.Error("wrong failing path")
			}
		}
	}
}

// Verifies: OSG-SVCX-31.04
func TestShadowRouteTransitionIsNotRetried(t *testing.T) {
	i, r, _, _ := inspectionFixture(t)
	cfg := testConfig()
	i.mode = "shadow"
	var legacy, verifier atomic.Int32
	read := i.read
	i.read = func(ctx context.Context, p *core.Pod, cfg Config) (EnvoyState, error) {
		legacy.Add(1)
		return read(ctx, p, cfg)
	}
	i.verifier = func(_ context.Context, _ *core.Pod, scope appsverifier.EnvoyScope) (appsverifier.EnvoyEvidence, error) {
		verifier.Add(1)
		if scope != envoyScope(cfg) {
			t.Error("unexpected installation scope")
		}
		// Model the RDS read before reattachment, with the same client and
		// upstream controls. The legacy observation already includes the route.
		return appsverifier.EnvoyEvidence{Client: true, Routes: []string{}, Upstreams: []string{
			upstreamCluster(proxy, r.Gateway.GatewayNamespace, 4443),
			upstreamCluster(serviceObjectName(r.Host), r.Gateway.GatewayNamespace, supervisorPort),
		}}, nil
	}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	state, err := i.Confirm(t.Context(), cfg)
	if err != nil || !state.Routes[r.Host] || !i.permits(r, time.Now()) {
		t.Fatal("shadow transition changed the authoritative response")
	}
	if legacy.Load() != 2 || verifier.Load() != 2 || strings.Count(logs.String(), `"event":"envoy_shadow_mismatch"`) != 2 || strings.Count(logs.String(), `"legacy_only_routes":1`) != 2 {
		t.Fatal("route difference retried or lost")
	}
}
