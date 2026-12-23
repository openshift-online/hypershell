package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// logBuffer collects log lines. Reads are safe while another goroutine logs.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLogs replaces the default logger for the test. The default logger is
// process-wide, so the buffer can also hold lines from unrelated goroutines.
func captureLogs(t *testing.T) *logBuffer {
	t.Helper()
	logs := &logBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return logs
}

// Verifies: OSG-SVCX-31.04
func TestShadowComparisonDiagnostics(t *testing.T) {
	logs := captureLogs(t)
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
	output := logs.String()
	for _, forbidden := range []string{"private-host", "other-host", "private-cluster", "other-cluster", "sensitive-response"} {
		if strings.Contains(output, forbidden) {
			t.Fatal("shadow diagnostic exposed sensitive data")
		}
	}
	// Count only the comparison events; see captureLogs.
	var events []map[string]any
	for line := range strings.Lines(output) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatalf("log line is not JSON: %v", err)
		}
		if event, _ := fields["event"].(string); strings.HasPrefix(event, "envoy_shadow_") {
			events = append(events, fields)
		}
	}
	expected := []string{"match", "mismatch", "mismatch", "match", "error", "match", "match"}
	if len(events) != len(expected) {
		t.Fatalf("got %d comparison events, want %d", len(events), len(expected))
	}
	for n, fields := range events {
		if fields["event"] != "envoy_shadow_"+expected[n] || fields["replica"] != "envoy" {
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
	logs := captureLogs(t)
	state, err := i.Confirm(t.Context(), cfg)
	if err != nil || !state.Routes[r.Host] || !i.permits(r, time.Now()) {
		t.Fatal("shadow transition changed the authoritative response")
	}
	if legacy.Load() != 2 || verifier.Load() != 2 || strings.Count(logs.String(), `"event":"envoy_shadow_mismatch"`) != 2 || strings.Count(logs.String(), `"legacy_only_routes":1`) != 2 {
		t.Fatal("route difference retried or lost")
	}
}
