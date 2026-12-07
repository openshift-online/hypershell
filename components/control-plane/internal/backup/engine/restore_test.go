package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/backupfake"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func restoreEvent() watcher.Event[*pb.GatewayRestore] {
	return watcher.Event[*pb.GatewayRestore]{Type: watcher.EventUpdated, ResourceID: testRestoreID}
}

// backedUpAndDeleted takes a backup with the backup engine, then simulates
// the gateway's deletion and finalization.
func backedUpAndDeleted(t *testing.T) *harness {
	t.Helper()
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "apps.test")
	h := newHarness()
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	if lastBackupUpdate(t, h.backups).GetPhase() != PhaseSucceeded {
		t.Fatalf("backup failed: %s", lastBackupUpdate(t, h.backups).GetMessage())
	}
	h.destroyGateway()
	return h
}

func checksOf(t *testing.T, r *pb.GatewayRestore) map[string]backupcontract.Check {
	t.Helper()
	var checks []backupcontract.Check
	if err := json.Unmarshal([]byte(r.GetChecksJson()), &checks); err != nil {
		t.Fatalf("checks: %v", err)
	}
	out := map[string]backupcontract.Check{}
	for _, c := range checks {
		out[c.Name] = c
	}
	return out
}

// Verifies: GTW-BKP-11.01
// Verifies: GTW-BKP-14.01
func TestRestoreOntoSourceClusterSucceeds(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseSucceeded || !r.GetProviderSecretsRestored() {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
	for name, c := range checksOf(t, r) {
		if !c.Passed {
			t.Errorf("check %s failed: %s", name, c.Detail)
		}
	}
	if len(checksOf(t, r)) != 7 {
		t.Fatalf("want 7 checks, got %d", len(checksOf(t, r)))
	}
	// Step 4 creates the gateway client with the derived ID, before the
	// service-account clients that need its roles; normal provisioning then
	// creates the console client with a new secret.
	if want := []string{testGatewayID, testGatewayID + "-console"}; strings.Join(h.keycloak.created, ",") != strings.Join(want, ",") {
		t.Fatalf("created clients = %v, want %v", h.keycloak.created, want)
	}
	if got := h.keycloak.clients[testGatewayID+"-console"]; got != newConsoleSecret {
		t.Fatal("the console client must get a new secret from normal provisioning, not the source's secret")
	}
	if c := checksOf(t, r)[backupcontract.CheckGatewayClients]; !strings.Contains(c.Detail, testGatewayID+"-console") {
		t.Fatalf("gateway-clients check = %+v, want both clients named", c)
	}
	if h.db.loaded == nil || h.db.loaded.OpenShellMigration != 10 {
		t.Fatal("the database dump must be loaded")
	}
	if len(h.agent.written) != 3 {
		t.Fatalf("provider secrets written = %d, want 3", len(h.agent.written))
	}
	if len(h.restores.restoreSA) != 1 || !strings.Contains(h.restores.restoreSA[0].GetServiceAccountsJson(), secretAccount) {
		t.Fatal("RestoreServiceAccountClients must receive the backed-up client secret")
	}
	react := h.restores.reactivate[0]
	if strings.Contains(react.GetServiceAccountsJson(), secretAccount) || strings.Contains(react.GetRecordJson(), secretAccount) {
		t.Fatal("ReactivateGateway must not receive client secrets")
	}
	if _, held, _ := h.hold.Held(t.Context(), testGatewayID); held {
		t.Fatal("the hold must be released after a successful restore")
	}
	if h.queue.reactivated < 2 {
		t.Fatal("the gateway must be re-driven through reconciliation after the hold is released")
	}
}

// Verifies: GTW-BKP-11.02
func TestRestoreOntoAnotherClusterOfTheHub(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterB)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if r := h.restores.last(); r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
	if len(h.db.provisioned) != 1 || len(h.vault.ensured) != 1 {
		t.Fatal("the database and Vault mount must be provisioned on the destination")
	}
}

// A control plane without the gateway bootstrap admin cannot move grants: the
// restore fails naming the step instead of dereferencing a missing port.
func TestRestoreWithoutWorkspacesFailsAtTheGrantMove(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	e.Workspaces = nil
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "service-account workspace grants") || !strings.Contains(r.GetMessage(), "bootstrap admin") {
		t.Fatalf("restore = %s %q, want Failed at the grant move", r.GetPhase(), r.GetMessage())
	}
}

// Verifies: GTW-BKP-12.01
func TestRestoreMovesServiceAccountGrants(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	got := map[string]openshellv1.WorkspaceRole{}
	for _, m := range h.session.members {
		if m.Subject == "old-subject" {
			t.Fatalf("old subject still a member of %s", m.Workspace)
		}
		if m.Subject == "new-subject" {
			got[m.Workspace] = m.Role
		}
	}
	if got["dev"] != openshellv1.WorkspaceRole_WORKSPACE_ROLE_USER || got["ci"] != openshellv1.WorkspaceRole_WORKSPACE_ROLE_USER {
		t.Fatalf("new subject memberships = %v", got)
	}
	if len(h.restores.complete) != 1 || h.restores.complete[0].GetServiceAccounts()[0].GetStatus() != "ready" {
		t.Fatal("the service account must be completed as ready")
	}
	if c := checksOf(t, h.restores.last())["service-accounts"]; !strings.Contains(c.Detail, "2 grants moved") {
		t.Fatalf("service-accounts check detail = %q", c.Detail)
	}
}

// Verifies: GTW-BKP-13.01
func TestRestoreListsSandboxesWithoutStartingThem(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	sandboxes := parseSandboxes(h.restores.last().GetSandboxesJson())
	if len(sandboxes) != 2 {
		t.Fatalf("sandboxes = %+v", sandboxes)
	}
	for _, s := range sandboxes {
		if s.RebuildState != backupcontract.RebuildPending {
			t.Fatalf("sandbox %s/%s state = %s, want pending", s.Workspace, s.Name, s.RebuildState)
		}
	}
	if len(h.session.created) != 0 {
		t.Fatal("no sandbox may be created with rebuild_sandboxes none")
	}
}

// Verifies: GTW-BKP-10.01
func TestCorruptedBackupIsRejectedWithoutChange(t *testing.T) {
	h := backedUpAndDeleted(t)
	key := backupcontract.ItemKey(testGatewayID, testBackupID, backupcontract.ItemDatabase)
	h.store.Objects[key][20] ^= 0xff
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "database") {
		t.Fatalf("restore = %s %q, want Failed naming the database item", r.GetPhase(), r.GetMessage())
	}
	assertNothingChanged(t, h)
}

// rewriteManifest applies edit to the stored manifest of the test backup.
func rewriteManifest(t *testing.T, h *harness, edit func(m *backupcontract.Manifest)) {
	t.Helper()
	key := backupcontract.ManifestKey(testGatewayID, testBackupID)
	var m backupcontract.Manifest
	if err := json.Unmarshal(h.store.Objects[key], &m); err != nil {
		t.Fatal(err)
	}
	edit(&m)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	h.store.Objects[key] = raw
}

// Verifies: GTW-BKP-10.01
// An item sealed for another gateway, another backup, or another item name,
// moved into this backup with matching digests and storage key, fails to open:
// its data key is wrapped, and its ciphertext sealed, under another AAD.
func TestRestoreRejectsAnItemSealedForAnotherContext(t *testing.T) {
	for name, foreign := range map[string]backup.ItemBinding{
		"other gateway": backup.NewItemBinding("gw-other", testBackupID, backupcontract.ItemDatabase),
		"other backup":  backup.NewItemBinding(testGatewayID, "bk-other", backupcontract.ItemDatabase),
		"other item":    backup.NewItemBinding(testGatewayID, testBackupID, backupcontract.ItemRecord),
	} {
		t.Run(name, func(t *testing.T) {
			h := backedUpAndDeleted(t)
			foreignStore := backupfake.NewStore()
			sealer := &BackupEngine{Settings: Settings{Store: foreignStore, KEK: h.kek}}
			plain, err := json.Marshal(testDump(10))
			if err != nil {
				t.Fatal(err)
			}
			item, err := sealer.sealAndPut(t.Context(), foreign, plain)
			if err != nil {
				t.Fatal(err)
			}
			ownKey := backupcontract.ItemKey(testGatewayID, testBackupID, backupcontract.ItemDatabase)
			h.store.Objects[ownKey] = foreignStore.Objects[item.StorageKey]
			rewriteManifest(t, h, func(m *backupcontract.Manifest) {
				for i := range m.Items {
					if m.Items[i].Name == backupcontract.ItemDatabase {
						moved := *item
						moved.Name, moved.StorageKey = backupcontract.ItemDatabase, ownKey
						m.Items[i] = moved
					}
				}
			})
			e := h.restoreEngine(testClusterA)
			if err := e.Handle(t.Context(), restoreEvent()); err != nil {
				t.Fatal(err)
			}
			r := h.restores.last()
			if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "item database") {
				t.Fatalf("restore = %s %q, want Failed naming the database item", r.GetPhase(), r.GetMessage())
			}
			assertNothingChanged(t, h)
		})
	}
}

// Verifies: GTW-BKP-10.01
// A manifest whose provider-secrets entry points at another backup's object is
// rejected before any item is read or pre-signed for the agent.
func TestProviderSecretsWithForeignStorageKeyIsRejectedBeforeDownload(t *testing.T) {
	h := backedUpAndDeleted(t)
	ownKey := backupcontract.ItemKey(testGatewayID, testBackupID, backupcontract.ItemProviderSecrets)
	foreignKey := backupcontract.ItemKey("gw-other", "bk-other", backupcontract.ItemProviderSecrets)
	h.store.Objects[foreignKey] = h.store.Objects[ownKey]
	rewriteManifest(t, h, func(m *backupcontract.Manifest) {
		for i := range m.Items {
			if m.Items[i].Name == backupcontract.ItemProviderSecrets {
				m.Items[i].StorageKey = foreignKey
			}
		}
	})
	h.store.Gets, h.store.Presigns = nil, nil
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "storage key of item provider-secrets") {
		t.Fatalf("restore = %s %q, want Failed naming the provider-secrets storage key", r.GetPhase(), r.GetMessage())
	}
	for _, k := range h.store.Gets {
		if k != backupcontract.ManifestKey(testGatewayID, testBackupID) {
			t.Fatalf("read %s before the storage keys were checked", k)
		}
	}
	if len(h.store.Presigns) != 0 || len(h.agent.requests) != 0 {
		t.Fatal("no URL may be pre-signed and no agent run for a foreign storage key")
	}
	assertNothingChanged(t, h)
}

func assertNothingChanged(t *testing.T, h *harness) {
	t.Helper()
	if len(h.restores.reactivate) != 0 {
		t.Fatal("the gateway must stay deleted")
	}
	if len(h.cluster.ensured) != 0 || len(h.db.provisioned) != 0 || len(h.vault.ensured) != 0 || len(h.keycloak.created) != 0 {
		t.Fatal("nothing may be created on the destination")
	}
	if _, held, _ := h.hold.Held(t.Context(), testGatewayID); held {
		t.Fatal("a failed verification must not hold the gateway")
	}
}

// Verifies: GTW-BKP-10.02
func TestBackupNewerThanDestinationOpenShellIsRejected(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	e.Settings.PinnedMigration = 9
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "10") || !strings.Contains(r.GetMessage(), "9") {
		t.Fatalf("restore = %s %q, want Failed naming both migrations", r.GetPhase(), r.GetMessage())
	}
	assertNothingChanged(t, h)
}

// Verifies: GTW-BKP-10.03
// The gateway and console client IDs derive from the gateway ID, so either
// left on the destination blocks the restore although neither is backed up.
func TestLeftoverKeycloakClientBlocksRestore(t *testing.T) {
	for _, leftover := range []string{testGatewayID, testGatewayID + "-console", "hs-sa-1"} {
		t.Run(leftover, func(t *testing.T) {
			h := backedUpAndDeleted(t)
			h.keycloak.clients[leftover] = "orphan"
			e := h.restoreEngine(testClusterA)
			if err := e.Handle(t.Context(), restoreEvent()); err != nil {
				t.Fatal(err)
			}
			r := h.restores.last()
			if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "Keycloak client "+leftover+" still exists") {
				t.Fatalf("restore = %s %q, want Failed naming the leftover client", r.GetPhase(), r.GetMessage())
			}
			if len(h.restores.reactivate) != 0 {
				t.Fatal("the gateway must stay deleted")
			}
		})
	}
}

// Verifies: GTW-BKP-10.04
// A format_version 1 manifest still lists the jwt-key item and a version 2
// manifest the keycloak-clients item, which this release neither writes nor
// restores: the restore refuses either before it changes anything.
func TestOlderFormatVersionManifestIsRejected(t *testing.T) {
	for version, item := range map[int]string{1: "jwt-key", 2: "keycloak-clients"} {
		t.Run(item, func(t *testing.T) {
			h := backedUpAndDeleted(t)
			rewriteManifest(t, h, func(m *backupcontract.Manifest) {
				m.FormatVersion = version
				m.Items = append(m.Items, backupcontract.ManifestItem{
					Name: item, Type: "json", StorageKey: backupcontract.ItemKey(testGatewayID, testBackupID, item),
				})
			})
			e := h.restoreEngine(testClusterA)
			if err := e.Handle(t.Context(), restoreEvent()); err != nil {
				t.Fatal(err)
			}
			r := h.restores.last()
			if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), fmt.Sprintf("unsupported format_version %d", version)) {
				t.Fatalf("restore = %s %q, want Failed naming the unsupported format_version", r.GetPhase(), r.GetMessage())
			}
			assertNothingChanged(t, h)
		})
	}
}

func TestMissingManifestIsAnIncompleteBackup(t *testing.T) {
	h := backedUpAndDeleted(t)
	delete(h.store.Objects, backupcontract.ManifestKey(testGatewayID, testBackupID))
	e := h.restoreEngine(testClusterA)
	_ = e.Handle(t.Context(), restoreEvent())
	if r := h.restores.last(); r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "incomplete backup") {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
}

func TestRestoreWithoutStoreFails(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	e.Settings.Store = nil
	_ = e.Handle(t.Context(), restoreEvent())
	if r := h.restores.last(); r.GetPhase() != RestorePhaseFailed || r.GetMessage() != "backup store not configured on cluster hyp0-spoke1" {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
}

func TestForeignTargetBundleIsClearedAndReported(t *testing.T) {
	h := newHarness()
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "apps.test")
	h.backups.snapshot.RecordJson = recordJSON("bundle-other")
	if err := h.backupEng.Handle(t.Context(), backupEvent()); err != nil {
		t.Fatal(err)
	}
	h.destroyGateway()
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	_ = json.Unmarshal([]byte(h.restores.reactivate[0].GetRecordJson()), &rec)
	if rec["target_bundle"] != nil {
		t.Fatalf("target_bundle = %v, want cleared", rec["target_bundle"])
	}
	if !strings.Contains(h.restores.last().GetMessage(), "bundle-other") {
		t.Fatalf("message %q must say the target bundle was cleared", h.restores.last().GetMessage())
	}
}

// Verifies: CTRL-CORE-23.02
// Verifies: GTW-BKP-11.03
// A restore found in Restoring with steps 1 and 2 complete resumes at step 3,
// and the gateway stays held until steps 1-5 are complete.
func TestRestoreResumesAtFirstIncompleteStep(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	h.restores.record.Phase = RestorePhaseRestoring
	h.restores.record.Message = stepMessage(2, "")
	h.restores.record.CompletedSteps = 2
	h.gateways.gw = testGateway("Pending")
	// Steps 1 and 2 ran before the restart.
	h.cluster.namespaces[testNamespace] = true
	heldDuringDatabase := false
	h.db.onProvision = func() {
		_, heldDuringDatabase, _ = h.hold.Held(context.Background(), testGatewayID)
	}
	provision := h.queue.onReact
	h.queue.onReact = func() {
		if _, held, _ := h.hold.Held(context.Background(), testGatewayID); !held {
			h.gateways.mu.Lock()
			h.gateways.gw = testGateway("Running")
			h.gateways.mu.Unlock()
		}
		provision()
	}
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if len(h.cluster.ensured) != 0 || len(h.agent.requests) != 0 {
		t.Fatal("steps 1 and 2 must not run again")
	}
	if len(h.db.provisioned) != 1 {
		t.Fatal("the restore must resume at step 3")
	}
	if !heldDuringDatabase {
		t.Fatal("provisioning must be held while step 3 runs")
	}
	if r := h.restores.last(); r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
}

func TestFailureAfterReactivationKeepsHoldAndErrorsAccounts(t *testing.T) {
	h := backedUpAndDeleted(t)
	h.db.loadErr = errors.New("load the schema: permission denied")
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "database") || !strings.Contains(r.GetMessage(), heldNote) || !r.GetHoldsGateway() {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
	if _, held, _ := h.hold.Held(t.Context(), testGatewayID); !held {
		t.Fatal("the hold must be kept after a failure past reactivation")
	}
	if len(h.gateways.statusSet) == 0 || !strings.Contains(h.gateways.statusSet[0], testRestoreID) {
		t.Fatal("the gateway status must name the failed restore")
	}
	if len(h.restores.complete) != 1 || h.restores.complete[0].GetServiceAccounts()[0].GetStatus() != "error" {
		t.Fatal("restored service accounts must move to error")
	}
	if holds := HoldsFromRestores([]*pb.GatewayRestore{r}); holds[testGatewayID] != testRestoreID {
		t.Fatal("a restart must reload the hold of a restore that failed after reactivation")
	}
}

// A permanent ReactivateGateway error means the gateway was not reactivated:
// the restore fails without holding the gateway, and nothing is recorded
// against the gateway or its service accounts (GTW-BKP-02, GTW-BKP-11).
func TestPermanentReactivationErrorFailsWithoutHold(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	h.restores.reactErr = status.Error(codes.InvalidArgument, "role_bindings_json may restore only gateway roles")
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "reactivation") || r.GetHoldsGateway() {
		t.Fatalf("restore = %s %q holds_gateway=%v", r.GetPhase(), r.GetMessage(), r.GetHoldsGateway())
	}
	if strings.Contains(r.GetMessage(), heldNote) {
		t.Fatalf("message claims the gateway is held: %q", r.GetMessage())
	}
	if _, held, _ := h.hold.Held(t.Context(), testGatewayID); held {
		t.Fatal("a gateway that was never reactivated must not stay held")
	}
	if len(h.gateways.statusSet) != 0 || len(h.restores.complete) != 0 {
		t.Fatal("a failed reactivation must not touch the gateway or its service accounts")
	}
	if _, ok := HoldsFromRestores([]*pb.GatewayRestore{r})[testGatewayID]; ok {
		t.Fatal("a restart must not hold a gateway whose reactivation failed")
	}
}

// A restore that fails in Checking keeps the hold, but does not try to record
// service-account outcomes, which the API server accepts only while Restoring.
func TestFailureInCheckingSkipsServiceAccountOutcomes(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	h.restores.record.Phase = RestorePhaseChecking
	h.restores.record.CompletedSteps = totalRestoreSteps
	if err := h.store.Delete(t.Context(), backupcontract.ManifestKey(testGatewayID, testBackupID)); err != nil {
		t.Fatal(err)
	}
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !r.GetHoldsGateway() {
		t.Fatalf("restore = %s %q holds_gateway=%v", r.GetPhase(), r.GetMessage(), r.GetHoldsGateway())
	}
	if strings.Contains(r.GetMessage(), "recording the failure was incomplete") {
		t.Fatalf("recording the failure was incomplete: %q", r.GetMessage())
	}
	if len(h.restores.complete) != 0 {
		t.Fatal("service-account outcomes were sent for a restore in Checking")
	}
}

// Verifies: GTW-BKP-13.02
func TestRebuildRequestedSandbox(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	entries := parseSandboxes(h.restores.record.GetSandboxesJson())
	for i := range entries {
		if entries[i].Workspace == "dev" && entries[i].Name == "agent-1" {
			entries[i].RebuildState = backupcontract.RebuildRequested
		}
	}
	raw, _ := json.Marshal(entries)
	h.restores.record.SandboxesJson = string(raw)
	h.session.sandboxes["dev/agent-1"] = &openshellv1.Sandbox{}
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if len(h.session.created) != 1 {
		t.Fatalf("created %d sandboxes, want 1", len(h.session.created))
	}
	req := h.session.created[0]
	if req.GetName() != "agent-1" || req.GetWorkspaceScope().GetWorkspace() != "dev" || req.GetWorkloadTemplate() != "" {
		t.Fatalf("create request = %v", req)
	}
	if req.GetSpec().GetProviderAttachmentEpoch() != "" || req.GetSpec().GetLogLevel() != "info" {
		t.Fatal("the stored spec must be used without provider_attachment_epoch")
	}
	if _, ok := req.GetAnnotations()["internal.openshell.ai/owner"]; ok || req.GetAnnotations()["note"] != "keep" {
		t.Fatalf("annotations = %v", req.GetAnnotations())
	}
	if req.GetLabels()["team"] != "a" {
		t.Fatal("labels must be kept")
	}
	if len(h.session.deleted) != 1 || h.session.deleted[0] != "dev/agent-1" {
		t.Fatal("the stale sandbox record must be deleted first")
	}
	for _, s := range parseSandboxes(h.restores.last().GetSandboxesJson()) {
		if s.Name == "agent-1" && s.RebuildState != backupcontract.RebuildRebuilt {
			t.Fatalf("agent-1 state = %s", s.RebuildState)
		}
		if s.Name == "agent-2" && s.RebuildState != backupcontract.RebuildPending {
			t.Fatalf("agent-2 state = %s", s.RebuildState)
		}
	}
}

func TestRebuildAllOnSuccess(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	h.restores.record.RebuildSandboxes = RebuildSandboxesAll
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if len(h.session.created) != 2 {
		t.Fatalf("rebuild_sandboxes all created %d sandboxes, want 2", len(h.session.created))
	}
}

// requestFirstSandbox marks the first listed sandbox of the restore requested,
// as the rebuild action does.
func requestFirstSandbox(t *testing.T, h *harness) {
	t.Helper()
	entries := parseSandboxes(h.restores.record.GetSandboxesJson())
	if len(entries) == 0 {
		t.Fatal("the restore lists no sandbox")
	}
	entries[0].RebuildState = backupcontract.RebuildRequested
	raw, _ := json.Marshal(entries)
	h.restores.record.SandboxesJson = string(raw)
}

// Verifies: GTW-BKP-13.02
// A restore onto another cluster rebuilds from the backup's objects: the
// destination may not read the backup record of the source cluster (the API
// answers NotFound), so the record is not consulted at all.
func TestRebuildProceedsWhenTheBackupRecordIsNotReadable(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	requestFirstSandbox(t, h)
	h.backups.notFound = true
	h.backups.getCalled = 0
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if got := parseSandboxes(h.restores.last().GetSandboxesJson())[0]; got.RebuildState != backupcontract.RebuildRebuilt {
		t.Fatalf("entry = %+v, want rebuilt", got)
	}
	if h.backups.getCalled != 0 {
		t.Fatalf("the rebuild read the backup record %d times", h.backups.getCalled)
	}
}

// A deleted backup (its manifest is gone, GTW-BKP-15) fails the requested
// rebuild with "backup deleted", and the failure sticks under the API server's
// merge of rebuild requests: a second pass changes nothing.
func TestRebuildFailsWhenTheBackupIsDeleted(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	requestFirstSandbox(t, h)
	if err := h.store.Delete(t.Context(), backupcontract.ManifestKey(testGatewayID, testBackupID)); err != nil {
		t.Fatal(err)
	}
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	got := parseSandboxes(h.restores.last().GetSandboxesJson())[0]
	if got.RebuildState != backupcontract.RebuildFailed || got.Message != MessageBackupDeleted {
		t.Fatalf("entry = %+v, want failed with %q", got, MessageBackupDeleted)
	}
	writes := len(h.restores.updates)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if len(h.restores.updates) != writes {
		t.Fatalf("a failed rebuild was written again: %d writes, want %d", len(h.restores.updates), writes)
	}
	if len(h.session.created) != 0 {
		t.Fatal("a sandbox was created from a deleted backup")
	}
}

func TestHoldsFromRestores(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(sec int) *pb.ObjectReference {
		return &pb.ObjectReference{Id: fmt.Sprintf("r-%d", sec), CreatedAt: timestamppb.New(base.Add(time.Duration(sec) * time.Second))}
	}
	restores := []*pb.GatewayRestore{
		{Metadata: at(1), GatewayId: "gw-a", Phase: RestorePhaseRestoring, CompletedSteps: 4},
		{Metadata: at(2), GatewayId: "gw-b", Phase: RestorePhaseRestoring, CompletedSteps: 5},
		{Metadata: at(3), GatewayId: "gw-c", Phase: RestorePhaseFailed, HoldsGateway: true},
		// The progress is read from the structured fields, never the message.
		{Metadata: at(4), GatewayId: "gw-d", Phase: RestorePhaseFailed, Message: "restore failed at database: x; " + heldNote},
		{Metadata: at(5), GatewayId: "gw-e", Phase: RestorePhaseRestoring, Message: "Restoring: reactivating the gateway"},
		// A newer succeeded restore of gw-f supersedes an older failed one.
		{Metadata: at(7), GatewayId: "gw-f", Phase: RestorePhaseSucceeded, Message: "Restore succeeded"},
		{Metadata: at(6), GatewayId: "gw-f", Phase: RestorePhaseFailed, HoldsGateway: true},
	}
	holds := HoldsFromRestores(restores)
	for gw, want := range map[string]bool{"gw-a": true, "gw-b": false, "gw-c": true, "gw-d": false, "gw-e": true, "gw-f": false} {
		if _, got := holds[gw]; got != want {
			t.Errorf("%s held = %v, want %v", gw, got, want)
		}
	}
}

// The 15-minute check timeout counts from checking_started_at, so a restore
// that entered Checking long ago fails its checks at once after a restart.
func TestChecksTimeOutFromCheckingStartedAt(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetCheckingStartedAt() == nil || r.GetCompletedSteps() != totalRestoreSteps {
		t.Fatalf("progress = steps %d, checking_started_at %v; want 5 and set", r.GetCompletedSteps(), r.GetCheckingStartedAt())
	}

	h2 := backedUpAndDeleted(t)
	e2 := h2.restoreEngine(testClusterA)
	h2.restores.record.Phase = RestorePhaseChecking
	h2.restores.record.CompletedSteps = totalRestoreSteps
	h2.restores.record.CheckingStartedAt = timestamppb.New(h2.now.Add(-time.Hour))
	h2.gateways.gw = testGateway("Running")
	// A check that cannot pass: the gateway and console clients are missing.
	if err := e2.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if got := h2.restores.last(); got.GetPhase() != RestorePhaseFailed || !strings.Contains(got.GetMessage(), "restore checks failed") {
		t.Fatalf("restore = %s %q, want Failed by the check timeout", got.GetPhase(), got.GetMessage())
	}
	if len(h2.restores.updates) != 1 {
		t.Fatalf("updates = %d, want one: the timeout had already passed", len(h2.restores.updates))
	}
}

// RestoreServiceAccountClients reports an account it could not recreate as
// error and keeps it restoring, so step 5 retries the call.
func TestRestoreRetriesServiceAccountClients(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	calls := 0
	created := h.restores.onRestore
	h.restores.onRestore = func() bool {
		calls++
		if calls == 1 {
			h.restores.accounts = []*pb.RestoredServiceAccount{{Id: "sa-1", OldSubject: "old-subject", Status: "error"}}
			return true
		}
		h.restores.accounts = []*pb.RestoredServiceAccount{{Id: "sa-1", OldSubject: "old-subject", NewSubject: "new-subject", Status: "restoring"}}
		return created()
	}
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("RestoreServiceAccountClients called %d times, want 2", calls)
	}
	if r := h.restores.last(); r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
}

// Verifies: GTW-BKP-11.04
// Step 4 creates only the gateway client, before step 5, because the
// service-account provisioner grants each account the gateway client's
// roles; the console client does not exist until normal provisioning runs.
func TestRestoreCreatesGatewayClientBeforeServiceAccounts(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	provision := h.restores.onRestore
	var gatewayClient, consoleClient bool
	h.restores.onRestore = func() bool {
		h.keycloak.mu.Lock()
		_, gatewayClient = h.keycloak.clients[testGatewayID]
		_, consoleClient = h.keycloak.clients[testGatewayID+"-console"]
		h.keycloak.mu.Unlock()
		return provision()
	}
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if !gatewayClient || consoleClient {
		t.Fatalf("at step 5: gateway client %v, console client %v; want only the gateway client", gatewayClient, consoleClient)
	}
	if r := h.restores.last(); r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
}

// Verifies: GTW-BKP-11.05
// Right after the reactivation, before step 1, the restore re-drives the
// gateway's undeleted RoleBindings through the Role Bridge queue, whose delete
// tombstones would otherwise drop every event for them; without it the owners
// never get their roles on the gateway client step 4 creates. A failure to
// re-drive them is retried, not a failed restore.
func TestRestoreReDrivesTheGatewayRoleBindings(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	var reactivatedFirst, namespaceLater bool
	h.bindings.onReact = func() error {
		h.restores.mu.Lock()
		reactivatedFirst = len(h.restores.reactivate) == 1
		h.restores.mu.Unlock()
		exists, _ := h.cluster.NamespaceExists(t.Context(), testGateway("Running").GetNamespace())
		namespaceLater = !exists
		return errors.New("role binding rb-1 still has a pending delete")
	}
	if err := e.Handle(t.Context(), restoreEvent()); err == nil {
		t.Fatal("a failure to re-drive the role bindings must be retried")
	}
	if !reactivatedFirst || !namespaceLater {
		t.Fatalf("role bindings re-driven after the reactivation %v, before step 1 %v; want both", reactivatedFirst, namespaceLater)
	}
	if r := h.restores.last(); r.GetPhase() == RestorePhaseFailed {
		t.Fatalf("restore = %s %q, want it retried", r.GetPhase(), r.GetMessage())
	}

	h.bindings.onReact = nil
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if r := h.restores.last(); r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
	if got := h.bindings.reactivated; len(got) != 2 || got[0] != testGatewayID || got[1] != testGatewayID {
		t.Fatalf("role bindings re-driven for %v, want %s on both passes", got, testGatewayID)
	}
}

// Verifies: GTW-BKP-11.05
// A role binding whose delete never completes cannot hold the restore
// forever: once re-driving has failed for the step timeout, the restore fails
// and keeps holding its reactivated gateway.
func TestRestoreFailsWhenRoleBindingsStayUnrecoverable(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	now := time.Now()
	e.Settings.Now = func() time.Time { return now }
	e.Settings.StepTimeout = time.Minute
	h.bindings.onReact = func() error { return errors.New("role binding rb-1 still has a pending delete") }
	if err := e.Handle(t.Context(), restoreEvent()); err == nil {
		t.Fatal("the first failure to re-drive the role bindings must be retried")
	}
	now = now.Add(2 * time.Minute)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "re-driving the role bindings") {
		t.Fatalf("restore = %s %q, want Failed at re-driving the role bindings", r.GetPhase(), r.GetMessage())
	}
	if !r.GetHoldsGateway() {
		t.Fatal("the failed restore must hold its reactivated gateway")
	}
}

// Verifies: GTW-BKP-14.01
// The gateway-clients check fails while the console client normal
// provisioning should have created is missing.
func TestGatewayClientsCheckNeedsTheConsoleClient(t *testing.T) {
	h := backedUpAndDeleted(t)
	e := h.restoreEngine(testClusterA)
	h.queue.onReact = nil
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), backupcontract.CheckGatewayClients) {
		t.Fatalf("restore = %s %q, want Failed by the gateway-clients check", r.GetPhase(), r.GetMessage())
	}
	if c := checksOf(t, r)[backupcontract.CheckGatewayClients]; c.Passed || !strings.Contains(c.Detail, "missing: "+testGatewayID+"-console") {
		t.Fatalf("gateway-clients check = %+v, want the console client missing", c)
	}
}

// A destination without a console host deploys no console, so the restore
// needs and checks only the gateway client.
func TestRestoreWithoutConsoleHostSucceeds(t *testing.T) {
	h := backedUpAndDeleted(t)
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "")
	e := h.restoreEngine(testClusterA)
	h.queue.onReact = nil
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q", r.GetPhase(), r.GetMessage())
	}
	if c := checksOf(t, r)[backupcontract.CheckGatewayClients]; !c.Passed || c.Detail != "present: "+testGatewayID {
		t.Fatalf("gateway-clients check = %+v, want only the gateway client", c)
	}
}
