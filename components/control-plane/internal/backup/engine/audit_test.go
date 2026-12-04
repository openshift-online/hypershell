package engine

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
)

// auditEvents captures the structured log for the rest of the test and
// returns a function that decodes every record emitted so far.
func auditEvents(t *testing.T) (func() []map[string]any, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prior) })
	return func() []map[string]any {
		var out []map[string]any
		for _, line := range bytes.Split(buf.Bytes(), []byte("\n")) {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			var rec map[string]any
			if err := json.Unmarshal(line, &rec); err != nil {
				t.Fatalf("log line is not JSON: %s", line)
			}
			out = append(out, rec)
		}
		return out
	}, &buf
}

func findEvent(events []map[string]any, name string) map[string]any {
	for _, e := range events {
		if e["event"] == name {
			return e
		}
	}
	return nil
}

// Verifies: GTW-BKP-16.01
// Every phase change emits gateway_backup.<phase> or gateway_restore.<phase>
// with the record ID, gateway ID, cluster, created_by, and outcome; each agent
// run emits gateway_backup_agent.<mode> with its entry count; no event carries
// secret material. A restore that fails verification is attributable through
// its gateway_restore.failed event.
func TestAuditEventsNameThePhaseAndCarryNoSecrets(t *testing.T) {
	read, raw := auditEvents(t)
	h := backedUpAndDeleted(t)
	key := backupcontract.ItemKey(testGatewayID, testBackupID, backupcontract.ItemDatabase)
	h.store.Objects[key][20] ^= 0xff
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	events := read()

	for _, name := range []string{"gateway_backup.running", "gateway_backup.succeeded"} {
		ev := findEvent(events, name)
		if ev == nil {
			t.Fatalf("no %s event", name)
		}
		if ev["backup_id"] != testBackupID || ev["gateway_id"] != testGatewayID || ev["cluster_id"] != testClusterA || ev["created_by"] != "admin" || ev["outcome"] == "" {
			t.Fatalf("%s fields = %v", name, ev)
		}
	}
	agent := findEvent(events, "gateway_backup_agent.backup")
	if agent == nil || agent["record_id"] != testBackupID || agent["entry_count"] != float64(3) {
		t.Fatalf("gateway_backup_agent.backup = %v", agent)
	}
	if findEvent(events, "gateway_restore.verifying") == nil {
		t.Fatal("no gateway_restore.verifying event")
	}
	failed := findEvent(events, "gateway_restore.failed")
	if failed == nil {
		t.Fatal("no gateway_restore.failed event")
	}
	if failed["restore_id"] != testRestoreID || failed["created_by"] != "admin" || failed["gateway_id"] != testGatewayID ||
		failed["cluster_id"] != testClusterA || !strings.Contains(failed["outcome"].(string), "database") {
		t.Fatalf("gateway_restore.failed fields = %v", failed)
	}
	r := h.restores.last()
	if r.GetCreatedBy() != "admin" || r.GetCompletedAt() == nil || !strings.Contains(r.GetMessage(), "database") {
		t.Fatalf("restore record = %+v, want created_by, completed_at, and the reason", r)
	}
	for _, secret := range []string{secretJWT, secretConsole, secretAccount, secretProviderV} {
		if strings.Contains(raw.String(), secret) {
			t.Fatalf("the log carries secret material %q", secret)
		}
	}
}
