package defaultworkspace

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"
)

// lockedBuffer is a bytes.Buffer that the logger and the test can share.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureInfoLogs sends the default logger to a JSON buffer at INFO for the
// rest of the test.
func captureInfoLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	logs := &lockedBuffer{}
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prior) })
	return logs
}

// gatewayCallRecords returns the "Default-workspace gateway call" records.
func gatewayCallRecords(t *testing.T, logs string) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		if record["msg"] == "Default-workspace gateway call" {
			records = append(records, record)
		}
	}
	return records
}

func hopMs(t *testing.T, record map[string]any, key string) float64 {
	t.Helper()
	value, ok := record[key].(float64)
	if !ok {
		t.Fatalf("record %v has no numeric %q", record, key)
	}
	return value
}

// Verifies: GTW-ACC-18.03
func TestManagerLogsTheHopsOfEachGatewayCall(t *testing.T) {
	logs := captureInfoLogs(t)
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), &fakeOpenShellClient{})
	request := validMemberRequest(tokenServer.URL)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := manager.AddMember(ctx, request); err != nil {
		t.Fatalf("AddMember() error = %v", err)
	}
	if _, err := manager.ListWorkspaceVisibility(ctx, VisibilityRequest{
		AdminSpec: request.AdminSpec, Endpoint: request.Endpoint,
	}); err != nil {
		t.Fatalf("ListWorkspaceVisibility() error = %v", err)
	}

	output := logs.String()
	records := gatewayCallRecords(t, output)
	if len(records) != 2 {
		t.Fatalf("gateway call records = %d, want one per call:\n%s", len(records), output)
	}
	for index, call := range []string{"add_member", "workspace_visibility"} {
		record := records[index]
		if record["level"] != "INFO" || record["call"] != call || record["gateway_id"] != request.GatewayID || record["outcome"] != "ok" {
			t.Fatalf("record %d = %v, want an INFO %s record for %s with outcome ok", index, record, call, request.GatewayID)
		}
		for _, hop := range []string{"admin_ms", "token_ms", "gateway_ms", "total_ms"} {
			if hopMs(t, record, hop) < 0 {
				t.Fatalf("record %d %s = %v, want a reached hop", index, hop, record[hop])
			}
		}
		if budget := hopMs(t, record, "budget_left_ms"); budget <= 0 || budget > 10_000 {
			t.Fatalf("record %d budget_left_ms = %v, want the part of the 10s deadline that was left", index, budget)
		}
	}
	if records[0]["token_cached"] != false || records[1]["token_cached"] != true {
		t.Fatalf("token_cached = %v, %v; want the second call to reuse the cached token", records[0]["token_cached"], records[1]["token_cached"])
	}
	for _, secret := range []string{request.Subject, "bootstrap-token", "one-time-secret", "bootstrap-subject"} {
		if strings.Contains(output, secret) {
			t.Fatalf("the logs contain %q, want no identity or credential data:\n%s", secret, output)
		}
	}
}

// Verifies: GTW-ACC-18.03
func TestManagerLogsTheHopThatTheDeadlineEnds(t *testing.T) {
	logs := captureInfoLogs(t)
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), blockingOpenShellClient{})
	request := validMemberRequest(tokenServer.URL)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := manager.AddMember(ctx, request); err == nil {
		t.Fatal("AddMember() error = nil, want the deadline error")
	}

	records := gatewayCallRecords(t, logs.String())
	if len(records) != 1 {
		t.Fatalf("gateway call records = %d, want 1:\n%s", len(records), logs.String())
	}
	record := records[0]
	if record["outcome"] != "deadline_exceeded" || record["reason"] != "" {
		t.Fatalf("outcome = %v, reason = %v; want deadline_exceeded without a failure reason", record["outcome"], record["reason"])
	}
	// The gateway hop used up the deadline, not the admin or token hop.
	if gateway := hopMs(t, record, "gateway_ms"); gateway < 100 {
		t.Fatalf("gateway_ms = %v, want the gateway hop to show the wait", gateway)
	}
}
