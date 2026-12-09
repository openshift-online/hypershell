package gatewayRestores

import (
	"encoding/json"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
)

func sandboxesJSON(t *testing.T, entries ...backupcontract.Sandbox) string {
	t.Helper()
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func onlyEntry(t *testing.T, stored *string) backupcontract.Sandbox {
	t.Helper()
	entries, svcErr := parseSandboxes(stored)
	if svcErr != nil || len(entries) != 1 {
		t.Fatalf("stored sandboxes = %v (%v)", stored, svcErr)
	}
	return entries[0]
}

// Verifies: GTW-BKP-13.02
// A control plane that acts on a request moves the entry to rebuilding, then
// to failed; both writes stick. A write that still shows the entry pending or
// failed is a stale list and keeps the request.
func TestMergeSandboxesKeepsOnlyUnseenRequests(t *testing.T) {
	requested := sandboxesJSON(t, backupcontract.Sandbox{Workspace: "dev", Name: "a", RebuildState: backupcontract.RebuildRequested})

	for _, stale := range []string{backupcontract.RebuildPending, backupcontract.RebuildFailed} {
		merged, svcErr := mergeSandboxes(&requested, sandboxesJSON(t, backupcontract.Sandbox{Workspace: "dev", Name: "a", RebuildState: stale, Message: "old"}))
		if svcErr != nil {
			t.Fatal(svcErr)
		}
		if got := onlyEntry(t, merged); got.RebuildState != backupcontract.RebuildRequested || got.Message != "" {
			t.Fatalf("stale %s write: entry = %+v, want requested", stale, got)
		}
	}

	rebuilding, svcErr := mergeSandboxes(&requested, sandboxesJSON(t, backupcontract.Sandbox{Workspace: "dev", Name: "a", RebuildState: backupcontract.RebuildRebuilding}))
	if svcErr != nil {
		t.Fatal(svcErr)
	}
	if got := onlyEntry(t, rebuilding); got.RebuildState != backupcontract.RebuildRebuilding {
		t.Fatalf("entry = %+v, want rebuilding", got)
	}
	failed, svcErr := mergeSandboxes(rebuilding, sandboxesJSON(t, backupcontract.Sandbox{Workspace: "dev", Name: "a", RebuildState: backupcontract.RebuildFailed, Message: "backup deleted"}))
	if svcErr != nil {
		t.Fatal(svcErr)
	}
	if got := onlyEntry(t, failed); got.RebuildState != backupcontract.RebuildFailed || got.Message != "backup deleted" {
		t.Fatalf("entry = %+v, want failed with backup deleted", got)
	}
}
