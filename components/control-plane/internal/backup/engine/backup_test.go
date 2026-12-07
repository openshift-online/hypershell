package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func backupEvent() watcher.Event[*pb.GatewayBackup] {
	return watcher.Event[*pb.GatewayBackup]{Type: watcher.EventUpdated, ResourceID: testBackupID}
}

func lastBackupUpdate(t *testing.T, f *fakeBackups) *pb.UpdateGatewayBackupStatusRequest {
	t.Helper()
	if len(f.updates) == 0 {
		t.Fatal("no status update")
	}
	return f.updates[len(f.updates)-1]
}

// Verifies: GTW-BKP-04.01
func TestBackupWithoutStoreFailsWithoutReadingTheDatabase(t *testing.T) {
	h := newHarness()
	h.backupEng.Settings.Store = nil
	h.backupEng.Settings.KEK = nil
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	u := lastBackupUpdate(t, h.backups)
	if u.GetPhase() != PhaseFailed || u.GetMessage() != "backup store not configured on cluster hyp0-spoke1" {
		t.Fatalf("status = %s %q", u.GetPhase(), u.GetMessage())
	}
	if h.db.dumpCalls != 0 {
		t.Fatal("the gateway database must not be read")
	}
	if len(h.agent.requests) != 0 {
		t.Fatal("no backup agent may run")
	}
}

// A backup of a gateway whose credential driver is not Vault fails with a
// message naming the driver, and runs no agent (GTW-BKP-04).
func TestBackupOfNonVaultGatewayNamesTheDriver(t *testing.T) {
	h := newHarness()
	var rec map[string]any
	if err := json.Unmarshal([]byte(h.backups.snapshot.GetRecordJson()), &rec); err != nil {
		t.Fatal(err)
	}
	rec["credential_driver"] = map[string]any{"type": "kubernetes"}
	raw, _ := json.Marshal(rec)
	h.backups.snapshot.RecordJson = string(raw)
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	u := lastBackupUpdate(t, h.backups)
	if u.GetPhase() != PhaseFailed || !strings.Contains(u.GetMessage(), `credential driver "kubernetes"`) || !strings.Contains(u.GetMessage(), "provider-secrets") {
		t.Fatalf("status = %s %q, want Failed naming the driver", u.GetPhase(), u.GetMessage())
	}
	if len(h.agent.requests) != 0 {
		t.Fatal("no backup agent may run")
	}
}

// Verifies: GTW-BKP-08.01
func TestBackupWritesEveryItemThenTheManifest(t *testing.T) {
	h := newHarness()
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	u := lastBackupUpdate(t, h.backups)
	if u.GetPhase() != PhaseSucceeded || u.GetCompletedAt() == nil {
		t.Fatalf("status = %s %q", u.GetPhase(), u.GetMessage())
	}
	if h.backups.updates[0].GetPhase() != PhaseRunning || h.backups.updates[0].GetStartedAt() == nil {
		t.Fatal("the backup must be set Running first")
	}
	// The agent's pre-signed URL is valid no longer than its Job may run.
	if len(h.agent.requests) != 1 || !strings.Contains(h.agent.requests[0].ObjectURL, "ttl=600") {
		t.Fatalf("agent requests %+v, want one URL valid for 600 seconds", h.agent.requests)
	}
	manifestKey := backupcontract.ManifestKey(testGatewayID, testBackupID)
	if got := h.store.Puts[len(h.store.Puts)-1]; got != manifestKey {
		t.Fatalf("last write = %s, want the manifest", got)
	}
	for _, item := range append(append([]string{}, controllerItems...), backupcontract.ItemProviderSecrets) {
		if _, ok := h.store.Objects[backupcontract.ItemKey(testGatewayID, testBackupID, item)]; !ok {
			t.Errorf("item %s was not written", item)
		}
	}
	var summary backupcontract.ManifestSummary
	if err := json.Unmarshal([]byte(u.GetManifestJson()), &summary); err != nil {
		t.Fatalf("manifest summary: %v", err)
	}
	if summary.FormatVersion != 3 || summary.OpenShellMigration != 10 || len(summary.Items) != 5 {
		t.Fatalf("summary = %+v", summary)
	}
	if strings.Contains(u.GetManifestJson(), "wrapped_key") {
		t.Fatal("the record's manifest summary must not carry wrapped keys")
	}
	var manifest backupcontract.Manifest
	if err := json.Unmarshal(h.store.Objects[manifestKey], &manifest); err != nil {
		t.Fatal(err)
	}
	for _, it := range manifest.Items {
		if it.Name == "jwt-key" {
			t.Error("the JWT signing key must not be backed up")
		}
		if it.Name == "keycloak-clients" {
			t.Error("the gateway and console Keycloak clients must not be backed up")
		}
		if it.WrappedKey == "" || it.Algorithm != backupcontract.AlgorithmAES256GCM {
			t.Errorf("item %s lacks a wrapped key or algorithm", it.Name)
		}
		if it.Name == backupcontract.ItemProviderSecrets && (it.EntryCount == nil || *it.EntryCount != 3) {
			t.Errorf("provider-secrets entry_count = %v, want 3", it.EntryCount)
		}
	}
}

// Verifies: GTW-BKP-07.01
func TestBackupObjectsAreCiphertext(t *testing.T) {
	h := newHarness()
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	for key, data := range h.store.Objects {
		if strings.HasSuffix(key, "manifest.json") {
			continue
		}
		for _, secret := range []string{secretConsole, secretAccount, secretRowValue, secretProviderV, "user-1"} {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("object %s contains plaintext %q", key, secret)
			}
		}
	}
	manifest := h.store.Objects[backupcontract.ManifestKey(testGatewayID, testBackupID)]
	for _, secret := range []string{secretConsole, secretAccount, secretRowValue, secretProviderV} {
		if bytes.Contains(manifest, []byte(secret)) {
			t.Errorf("manifest contains plaintext %q", secret)
		}
	}
}

// Verifies: GTW-BKP-08.02
func TestBackupDatabaseFailureLeavesNoCompleteLookingBackup(t *testing.T) {
	h := newHarness()
	h.db.dumpErr = errors.New("connection reset")
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	u := lastBackupUpdate(t, h.backups)
	if u.GetPhase() != PhaseFailed || !strings.Contains(u.GetMessage(), "database") {
		t.Fatalf("status = %s %q, want Failed naming the database step", u.GetPhase(), u.GetMessage())
	}
	if len(h.store.Objects) != 0 {
		t.Fatalf("objects left behind: %v", h.store.Keys())
	}
}

func TestBackupUploadFailureDeletesWrittenObjects(t *testing.T) {
	h := newHarness()
	h.store.Fail["put:"+backupcontract.ItemKey(testGatewayID, testBackupID, backupcontract.ItemServiceAccounts)] = errors.New("503")
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	u := lastBackupUpdate(t, h.backups)
	if u.GetPhase() != PhaseFailed || !strings.Contains(u.GetMessage(), "upload") {
		t.Fatalf("status = %s %q", u.GetPhase(), u.GetMessage())
	}
	if len(h.store.Objects) != 0 {
		t.Fatalf("written objects were not deleted: %v", h.store.Keys())
	}
	if _, ok := h.store.Objects[backupcontract.ManifestKey(testGatewayID, testBackupID)]; ok {
		t.Fatal("no manifest may be written")
	}
}

func TestBackupCleanupFailureIsReported(t *testing.T) {
	h := newHarness()
	h.db.dumpErr = errors.New("boom")
	h.store.Objects[backupcontract.ItemKey(testGatewayID, testBackupID, "record")] = []byte("x")
	h.store.Fail["delete:"+backupcontract.ItemKey(testGatewayID, testBackupID, "record")] = errors.New("denied")
	_ = h.backupEng.Handle(t.Context(), backupEvent())
	if !strings.Contains(lastBackupUpdate(t, h.backups).GetMessage(), "denied") {
		t.Fatal("a deletion failure must be reported in the message")
	}
}

func TestBackupOfGatewayDeletedDuringBackup(t *testing.T) {
	h := newHarness()
	h.backups.snapErr = status.Error(codes.FailedPrecondition, "gateway deleted during backup")
	h.gateways.notFound = true
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	if got := lastBackupUpdate(t, h.backups).GetMessage(); got != MessageGatewayDeleted {
		t.Fatalf("message = %q, want %q", got, MessageGatewayDeleted)
	}
}

// Verifies: CTRL-CORE-23.01
// A backup found Running on resync after a restart runs again from the start.
func TestBackupLeftRunningIsRunAgain(t *testing.T) {
	h := newHarness()
	h.backups.record.Phase = PhaseRunning
	h.store.Objects[backupcontract.ItemKey(testGatewayID, testBackupID, "stale")] = []byte("partial")
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	if lastBackupUpdate(t, h.backups).GetPhase() != PhaseSucceeded {
		t.Fatal("a backup left Running must be run again")
	}
	if _, ok := h.store.Objects[backupcontract.ItemKey(testGatewayID, testBackupID, "stale")]; ok {
		t.Fatal("objects of the earlier attempt must be deleted")
	}
}

func TestBackupIgnoresFinishedAndForeignRecords(t *testing.T) {
	h := newHarness()
	h.backups.record.Phase = PhaseSucceeded
	_ = h.backupEng.Handle(t.Context(), backupEvent())
	h.backups.record.Phase = PhasePending
	h.backups.record.ClusterId = testClusterB
	_ = h.backupEng.Handle(t.Context(), backupEvent())
	if len(h.backups.updates) != 0 {
		t.Fatal("finished and foreign backups must not be touched")
	}
}

func TestDeletedBackupObjectsAreRemoved(t *testing.T) {
	h := newHarness()
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	h.store.Objects["gateways/other/keep/manifest.json"] = []byte("{}")
	err := h.backupEng.Handle(t.Context(), watcher.Event[*pb.GatewayBackup]{Type: watcher.EventDeleted, ResourceID: testBackupID})
	if err != nil {
		t.Fatal(err)
	}
	if keys := h.store.Keys(); len(keys) != 1 || keys[0] != "gateways/other/keep/manifest.json" {
		t.Fatalf("remaining objects = %v", keys)
	}
}

func TestDeletedBackupRetriesUntilObjectsAreGone(t *testing.T) {
	h := newHarness()
	key := backupcontract.ItemKey(testGatewayID, testBackupID, "record")
	h.store.Objects[key] = []byte("x")
	h.store.Fail["delete:"+key] = errors.New("503")
	err := h.backupEng.Handle(context.Background(), watcher.Event[*pb.GatewayBackup]{
		Type: watcher.EventDeleted, ResourceID: testBackupID, Resource: &pb.GatewayBackup{GatewayId: testGatewayID},
	})
	if err == nil {
		t.Fatal("a failed deletion must return an error so it is retried")
	}
}

// The manifest goes first, and the items stay until it is gone, so a backup
// whose manifest exists is always whole (GTW-BKP-13, GTW-BKP-15).
func TestDeletedBackupKeepsItemsWhileTheManifestRemains(t *testing.T) {
	h := newHarness()
	manifest := backupcontract.ManifestKey(testGatewayID, testBackupID)
	item := backupcontract.ItemKey(testGatewayID, testBackupID, "record")
	h.store.Objects[manifest] = []byte("{}")
	h.store.Objects[item] = []byte("x")
	h.store.Fail["delete:"+manifest] = errors.New("503")
	ev := watcher.Event[*pb.GatewayBackup]{Type: watcher.EventDeleted, ResourceID: testBackupID, Resource: &pb.GatewayBackup{GatewayId: testGatewayID}}
	if err := h.backupEng.Handle(context.Background(), ev); err == nil {
		t.Fatal("a failed manifest deletion must return an error so it is retried")
	}
	if _, ok := h.store.Objects[item]; !ok {
		t.Fatal("an item was deleted while the manifest remained")
	}
	delete(h.store.Fail, "delete:"+manifest)
	if err := h.backupEng.Handle(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if len(h.store.Deletes) < 2 || h.store.Deletes[len(h.store.Deletes)-2] != manifest {
		t.Fatalf("deletes = %v, want the manifest before the item", h.store.Deletes)
	}
	if keys := h.store.Keys(); len(keys) != 0 {
		t.Fatalf("remaining objects = %v", keys)
	}
}
