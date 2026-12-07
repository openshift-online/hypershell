package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/pkg/gatewayhealth"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agentjob"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/reconciler"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Service-account statuses the restore writes (openshell-gateway-service-
// accounts.spec.md).
const (
	accountReady   = "ready"
	accountExpired = "expired"
	accountError   = "error"
)

// RestoreEngine verifies, applies, and checks the GatewayRestores whose
// destination is this controller's cluster (GTW-BKP-10 to GTW-BKP-14), and
// rebuilds requested sandboxes (GTW-BKP-13).
type RestoreEngine struct {
	Settings   Settings
	Restores   pb.GatewayRestoreServiceClient
	Gateways   pb.GatewayServiceClient
	Cluster    Cluster
	Keycloak   Keycloak
	Database   Database
	Vault      Vault
	Agent      Agent
	Workspaces Workspaces
	Queue      GatewayQueue
	// RoleBindings is nil only in tests that do not exercise the Role Bridge.
	RoleBindings RoleBindingQueue
	Hold         Hold

	// redriveSince records, per restore, when re-driving its role bindings
	// first failed, so a binding whose delete never completes fails the
	// restore after the step timeout instead of holding it forever.
	redriveMu    sync.Mutex
	redriveSince map[string]time.Time
}

var _ watcher.Handler[*pb.GatewayRestore] = (*RestoreEngine)(nil)

// restoreRun is one pass over a restore.
type restoreRun struct {
	r    *pb.GatewayRestore
	lb   *loadedBackup
	note string
	// record is the record item with a foreign target_bundle cleared.
	record []byte
	// accounts is the outcome of RestoreServiceAccountClients.
	accounts []*pb.RestoredServiceAccount
}

// Handle reconciles one GatewayRestore event. The record is re-read so a stale
// event cannot rerun a step (STD-RCON-01); every step is idempotent, so a
// restart resumes from the durable progress (GTW-BKP-11, CTRL-CORE-23.02).
func (e *RestoreEngine) Handle(ctx context.Context, ev watcher.Event[*pb.GatewayRestore]) error {
	if ev.Type == watcher.EventDeleted {
		// Deleting a GatewayRestore soft-deletes the record only (GTW-BKP-15).
		return nil
	}
	r, err := e.get(ctx, ev.ResourceID)
	if err != nil || r == nil {
		return err
	}
	if r.GetClusterId() != e.Settings.ClusterID {
		return nil
	}
	switch r.GetPhase() {
	case RestorePhaseFailed:
		return nil
	case RestorePhaseSucceeded:
		return e.rebuildRequested(ctx, r)
	}
	if e.Settings.Store == nil || e.Settings.KEK == nil {
		if r.GetPhase() == RestorePhasePending || r.GetPhase() == RestorePhaseVerifying {
			return e.setFailed(ctx, r, e.Settings.storeNotConfigured())
		}
		return e.failAfterReactivation(ctx, &restoreRun{r: r}, "configuration", errors.New(e.Settings.storeNotConfigured()))
	}
	switch r.GetPhase() {
	case RestorePhasePending, RestorePhaseVerifying, "":
		return e.verifyAndStart(ctx, r)
	case RestorePhaseRestoring:
		run, err := e.reload(ctx, r)
		if err != nil {
			return e.failAfterReactivation(ctx, &restoreRun{r: r}, "reading the backup", err)
		}
		return e.resume(ctx, run, completedSteps(r))
	case RestorePhaseChecking:
		run, err := e.reload(ctx, r)
		if err != nil {
			return e.failAfterReactivation(ctx, &restoreRun{r: r}, "reading the backup", err)
		}
		if run.accounts, err = e.accountOutcomes(ctx, run); err != nil {
			return err
		}
		return e.check(ctx, run)
	}
	return nil
}

func (e *RestoreEngine) get(ctx context.Context, id string) (*pb.GatewayRestore, error) {
	resp, err := e.Restores.GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: id})
	if status.Code(err) == codes.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read gateway restore %s: %w", id, err)
	}
	return resp.GetGatewayRestore(), nil
}

func (e *RestoreEngine) audit(ctx context.Context, r *pb.GatewayRestore, phase, outcome string) {
	backup.AuditRestore(ctx, phase, backup.AuditFields{
		ID: r.GetMetadata().GetId(), GatewayID: r.GetGatewayId(), ClusterID: r.GetClusterId(),
		CreatedBy: r.GetCreatedBy(), Outcome: outcome,
	})
}

// update writes the restore status and refreshes r from the response.
func (e *RestoreEngine) update(ctx context.Context, r *pb.GatewayRestore, req *pb.UpdateGatewayRestoreStatusRequest) error {
	req.Id = r.GetMetadata().GetId()
	if req.StartedAt == nil {
		req.StartedAt = r.GetStartedAt()
	}
	if req.CompletedAt == nil {
		req.CompletedAt = r.GetCompletedAt()
	}
	phaseChanged := req.Phase != r.GetPhase()
	resp, err := e.Restores.UpdateGatewayRestoreStatus(ctx, req)
	if err != nil {
		return fmt.Errorf("update gateway restore %s: %w", req.Id, err)
	}
	if updated := resp.GetGatewayRestore(); updated != nil {
		proto.Reset(r)
		proto.Merge(r, updated)
	} else {
		r.Phase, r.Message = req.Phase, req.Message
		r.StartedAt, r.CompletedAt = req.StartedAt, req.CompletedAt
		if req.ChecksJson != nil {
			r.ChecksJson = *req.ChecksJson
		}
		if req.SandboxesJson != nil {
			r.SandboxesJson = *req.SandboxesJson
		}
		if req.ProviderSecretsRestored != nil {
			r.ProviderSecretsRestored = *req.ProviderSecretsRestored
		}
		if req.CompletedSteps != nil {
			r.CompletedSteps = *req.CompletedSteps
		}
		if req.CheckingStartedAt != nil {
			r.CheckingStartedAt = req.CheckingStartedAt
		}
		if req.HoldsGateway != nil {
			r.HoldsGateway = *req.HoldsGateway
		}
	}
	if phaseChanged {
		e.audit(ctx, r, req.Phase, req.Message)
	}
	return nil
}

// setFailed fails a restore that has changed nothing (GTW-BKP-10).
func (e *RestoreEngine) setFailed(ctx context.Context, r *pb.GatewayRestore, message string) error {
	e.redriveDone(r.GetMetadata().GetId())
	return e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
		Phase: RestorePhaseFailed, Message: message, CompletedAt: timestamppb.New(e.Settings.now()),
	})
}

// verifyAndStart runs GTW-BKP-10 in Verifying and, when every check passes,
// sets Restoring and applies the restore.
func (e *RestoreEngine) verifyAndStart(ctx context.Context, r *pb.GatewayRestore) error {
	if r.GetPhase() != RestorePhaseVerifying {
		if err := e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
			Phase: RestorePhaseVerifying, Message: "Verifying the backup", StartedAt: timestamppb.New(e.Settings.now()),
		}); err != nil {
			return err
		}
	}
	run, err := e.reload(ctx, r)
	if err != nil {
		var ve *verifyError
		if errors.As(err, &ve) {
			return e.setFailed(ctx, r, "verification failed: "+ve.Error())
		}
		return err
	}
	if err := e.checkLeftovers(ctx, run); err != nil {
		var ve *verifyError
		if errors.As(err, &ve) {
			return e.setFailed(ctx, r, "verification failed: "+ve.Error())
		}
		return err
	}
	// Hold before reactivating, so the reactivation event cannot provision
	// the gateway (GTW-BKP-11).
	e.Hold.Hold(r.GetGatewayId(), r.GetMetadata().GetId())
	if err := e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
		Phase: RestorePhaseRestoring, Message: withNote("Restoring: reactivating the gateway", run.note),
	}); err != nil {
		e.Hold.Release(r.GetGatewayId(), r.GetMetadata().GetId())
		return err
	}
	return e.resume(ctx, run, 0)
}

// reload reads and verifies the backup and prepares the record item. It
// changes nothing, so it runs again on every resume.
func (e *RestoreEngine) reload(ctx context.Context, r *pb.GatewayRestore) (*restoreRun, error) {
	lb, err := loadBackup(ctx, e.Settings.Store, e.Settings.KEK, r.GetGatewayId(), r.GetBackupId())
	if err != nil {
		return nil, err
	}
	if lb.manifest.OpenShellMigration > e.Settings.PinnedMigration {
		return nil, &verifyError{check: "OpenShell migration", err: fmt.Errorf(
			"the backup's openshell_migration %d is newer than migration %d, the highest this controller's OpenShell release ships",
			lb.manifest.OpenShellMigration, e.Settings.PinnedMigration)}
	}
	record, note, err := clearTargetBundle(lb.recordJSON, e.Settings.DeployedBundle)
	if err != nil {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemRecord, err: err}
	}
	return &restoreRun{r: r, lb: lb, note: note, record: record}, nil
}

// checkLeftovers fails when any leftover of the gateway exists on the
// destination (GTW-BKP-10 step 6).
func (e *RestoreEngine) checkLeftovers(ctx context.Context, run *restoreRun) error {
	gatewayID := run.r.GetGatewayId()
	namespace := run.lb.record.namespace()
	if exists, err := e.Cluster.NamespaceExists(ctx, namespace); err != nil {
		return fmt.Errorf("check leftover namespace: %w", err)
	} else if exists {
		return &verifyError{check: "leftover", err: fmt.Errorf("namespace %s still exists", namespace)}
	}
	if exists, err := e.Vault.MountExists(ctx, namespace); err != nil {
		return fmt.Errorf("check leftover Vault mount: %w", err)
	} else if exists {
		return &verifyError{check: "leftover", err: fmt.Errorf("Vault mount %s still exists", gateway.VaultMountForNamespace(namespace))}
	}
	if exists, err := e.Database.Exists(ctx, gatewayID); err != nil {
		return fmt.Errorf("check leftover database: %w", err)
	} else if exists {
		return &verifyError{check: "leftover", err: fmt.Errorf("database %s still exists", gateway.GatewayDatabaseRole(gatewayID))}
	}
	clientIDs, err := run.lb.restoredClientIDs(gatewayID)
	if err != nil {
		return &verifyError{check: "decode", item: backupcontract.ItemRecord, err: err}
	}
	for _, clientID := range clientIDs {
		exists, err := e.Keycloak.ClientExists(ctx, clientID)
		if err != nil {
			return fmt.Errorf("check leftover Keycloak client: %w", err)
		}
		if exists {
			return &verifyError{check: "leftover", err: fmt.Errorf("Keycloak client %s still exists", clientID)}
		}
	}
	return nil
}

// redriveExpired records the first failed re-drive of restoreID and reports
// whether the step timeout has passed since then.
func (e *RestoreEngine) redriveExpired(restoreID string) bool {
	e.redriveMu.Lock()
	defer e.redriveMu.Unlock()
	now := e.Settings.now()
	if e.redriveSince == nil {
		e.redriveSince = map[string]time.Time{}
	}
	since, ok := e.redriveSince[restoreID]
	if !ok {
		e.redriveSince[restoreID] = now
		return false
	}
	return !now.Before(since.Add(e.Settings.stepTimeout()))
}

// redriveDone forgets the re-drive failures of restoreID.
func (e *RestoreEngine) redriveDone(restoreID string) {
	e.redriveMu.Lock()
	defer e.redriveMu.Unlock()
	delete(e.redriveSince, restoreID)
}

// resume applies the restore from the first incomplete step (GTW-BKP-11).
func (e *RestoreEngine) resume(ctx context.Context, run *restoreRun, done int) error {
	r := run.r
	restoreID, gatewayID := r.GetMetadata().GetId(), r.GetGatewayId()
	if done < totalRestoreSteps {
		e.Hold.Hold(gatewayID, restoreID)
		if _, err := e.Restores.ReactivateGateway(ctx, &pb.ReactivateGatewayRequest{
			RestoreId: restoreID, RecordJson: string(run.record), RoleBindingsJson: string(run.lb.roleBindings),
			ServiceAccountsJson: string(nonEmptyJSON(string(run.lb.serviceAccounts.Snapshot))),
		}); err != nil {
			if isPermanent(err) {
				// The gateway was not reactivated (a repeated call for the
				// same restore succeeds), so nothing is held: the restore
				// fails without holds_gateway (GTW-BKP-02, GTW-BKP-11).
				e.Hold.Release(gatewayID, restoreID)
				return e.setFailed(ctx, r, fmt.Sprintf("restore failed at reactivation: %v", err))
			}
			return fmt.Errorf("reactivate gateway %s: %w", gatewayID, err)
		}
		if err := e.reactivateInQueue(ctx, gatewayID); err != nil {
			return err
		}
		if e.RoleBindings != nil {
			// The bindings' assignments retry until step 4 creates the
			// gateway client.
			if err := e.RoleBindings.ReactivateGateway(ctx, gatewayID); err != nil {
				if e.redriveExpired(restoreID) {
					e.redriveDone(restoreID)
					return e.failAfterReactivation(ctx, run, "re-driving the role bindings", err)
				}
				return fmt.Errorf("re-drive the role bindings of gateway %s: %w", gatewayID, err)
			}
			e.redriveDone(restoreID)
		}
	}
	gw, err := e.gateway(ctx, gatewayID)
	if err != nil {
		return err
	}
	namespace := gw.GetNamespace()
	steps := []func(context.Context, *restoreRun, *pb.Gateway) error{
		e.stepNamespace, e.stepVault, e.stepDatabase, e.stepKeycloak, e.stepServiceAccounts,
	}
	for n := done + 1; n <= totalRestoreSteps; n++ {
		if namespace == "" {
			return e.failAfterReactivation(ctx, run, stepNames[n], errors.New("the reactivated gateway has no namespace"))
		}
		step := steps[n-1]
		if err := e.retryStep(ctx, stepNames[n], func() error { return step(ctx, run, gw) }); err != nil {
			if ctx.Err() != nil {
				// Shutting down: the restore resumes from this step after a
				// restart (GTW-BKP-11 "Restart").
				return err
			}
			return e.failAfterReactivation(ctx, run, stepNames[n], err)
		}
		if n == totalRestoreSteps {
			// Release the hold before recording step 5, so a restart that
			// reads step 5 never finds the gateway still held in process.
			e.Hold.Release(gatewayID, restoreID)
		}
		steps := int32(n)
		if err := e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
			Phase: r.GetPhase(), Message: stepMessage(n, run.note), CompletedSteps: &steps,
		}); err != nil {
			return err
		}
	}
	e.Hold.Release(gatewayID, restoreID)
	// Normal provisioning now adopts what steps 1-5 created.
	if err := e.reactivateInQueue(ctx, gatewayID); err != nil {
		return err
	}
	if err := e.waitReady(ctx, gatewayID); err != nil {
		return e.failAfterReactivation(ctx, run, "waiting for the gateway to become ready", err)
	}
	if run.accounts, err = e.accountOutcomes(ctx, run); err != nil {
		return err
	}
	if err := e.moveGrants(ctx, run); err != nil {
		return e.failAfterReactivation(ctx, run, "service-account workspace grants", err)
	}
	sandboxes, err := e.listSandboxes(run)
	if err != nil {
		return e.failAfterReactivation(ctx, run, "listing sandboxes", err)
	}
	if err := e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
		Phase: RestorePhaseChecking, Message: withNote("Checking the restored gateway", run.note), SandboxesJson: &sandboxes,
		CheckingStartedAt: timestamppb.New(e.Settings.now()),
	}); err != nil {
		return err
	}
	return e.check(ctx, run)
}

func (e *RestoreEngine) gateway(ctx context.Context, gatewayID string) (*pb.Gateway, error) {
	resp, err := e.Gateways.GetGateway(ctx, &pb.GetGatewayRequest{Id: gatewayID})
	if err != nil {
		return nil, fmt.Errorf("read gateway %s: %w", gatewayID, err)
	}
	return resp.GetGateway(), nil
}

// reactivateInQueue supersedes the gateway's delete tombstone and enqueues
// its current record (GTW-DEL-12).
func (e *RestoreEngine) reactivateInQueue(ctx context.Context, gatewayID string) error {
	if e.Queue == nil {
		return nil
	}
	gw, err := e.gateway(ctx, gatewayID)
	if err != nil {
		return err
	}
	if !e.Queue.Reactivate(gw) {
		return fmt.Errorf("gateway %s still has a pending delete in the reconcile queue; retrying", gatewayID)
	}
	return nil
}

// stepNamespace is step 1: the namespace. It creates no JWT signing key
// Secret: OpenShell's certificate generator creates a new key when the
// released gateway is provisioned (GTW-BKP-05).
func (e *RestoreEngine) stepNamespace(ctx context.Context, _ *restoreRun, gw *pb.Gateway) error {
	return e.Cluster.EnsureNamespace(ctx, gw.GetNamespace())
}

// stepVault is step 2: the Vault mount and the agent's restore of every
// provider secret, whose count must equal the manifest's entry_count.
func (e *RestoreEngine) stepVault(ctx context.Context, run *restoreRun, gw *pb.Gateway) error {
	if err := e.Vault.EnsureMount(ctx, gw.GetNamespace()); err != nil {
		return err
	}
	ps := run.lb.providerSecrets
	url, err := e.Settings.Store.PresignGet(ctx, ps.StorageKey, agentURLTTL)
	if err != nil {
		return fmt.Errorf("pre-sign download: %w", err)
	}
	report, err := e.Agent.Run(ctx, agentjob.Request{
		Mode: backup.AgentModeRestore, Namespace: gw.GetNamespace(), GatewayID: run.r.GetGatewayId(),
		RecordID: run.r.GetMetadata().GetId(), ClusterID: run.r.GetClusterId(), ObjectURL: url,
		Binding: backup.ItemBinding{
			FormatVersion: run.lb.manifest.FormatVersion, GatewayID: run.r.GetGatewayId(),
			BackupID: run.r.GetBackupId(), Item: backupcontract.ItemProviderSecrets,
		},
		Expect: &backup.AgentExpectation{
			CiphertextSize: ps.CiphertextSize, CiphertextSHA256: ps.CiphertextSHA256, SHA256: ps.SHA256,
			EntryCount: *ps.EntryCount, WrappedKey: ps.WrappedKey,
		},
	})
	if err != nil {
		return err
	}
	backup.AuditAgent(ctx, backup.AgentModeRestore, backup.AuditFields{
		ID: run.r.GetMetadata().GetId(), GatewayID: run.r.GetGatewayId(), ClusterID: run.r.GetClusterId(),
		CreatedBy: run.r.GetCreatedBy(), Outcome: "succeeded",
	}, report.EntriesWritten)
	if report.EntriesWritten != *ps.EntryCount {
		return fmt.Errorf("the backup agent wrote %d provider secrets, the manifest lists %d", report.EntriesWritten, *ps.EntryCount)
	}
	return nil
}

// stepDatabase is step 3: provision gw_<id> and its login role through the
// normal path, then load the schema, rows, and sequence values.
func (e *RestoreEngine) stepDatabase(ctx context.Context, run *restoreRun, gw *pb.Gateway) error {
	if err := e.Database.Provision(ctx, gw.GetNamespace(), run.r.GetGatewayId()); err != nil {
		return err
	}
	return e.Database.Load(ctx, run.r.GetGatewayId(), run.lb.db)
}

// stepKeycloak is step 4: the gateway client, with the client ID derived from
// the gateway ID. Nothing comes from the backup: the client is public and has
// no secret. It is created before step 5 because service-account provisioning
// grants each account the gateway client's roles. The console client, with a
// new secret, comes from normal provisioning after the hold is released
// (GTW-BKP-05, GTW-BKP-11).
func (e *RestoreEngine) stepKeycloak(ctx context.Context, run *restoreRun, gw *pb.Gateway) error {
	clientID, err := reconciler.GatewayKeycloakClientID(run.r.GetGatewayId(), gw)
	if err != nil {
		return fmt.Errorf("gateway client ID of the restored gateway: %w", err)
	}
	return e.Keycloak.EnsureGatewayClient(ctx, clientID)
}

// stepServiceAccounts is step 5: the API server recreates each restored
// service account's client with its backed-up client ID and secret.
// An account the API server could not recreate comes back in status error
// and stays restoring, so the call is retried a few times; recreated
// accounts are skipped on a retry.
func (e *RestoreEngine) stepServiceAccounts(ctx context.Context, run *restoreRun, _ *pb.Gateway) error {
	var failed []string
	for attempt := 0; attempt < serviceAccountAttempts; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, e.Settings.pollInterval()); err != nil {
				return err
			}
		}
		accounts, err := e.restoreAccounts(ctx, run)
		if err != nil {
			return err
		}
		failed = failed[:0]
		for _, a := range accounts {
			if a.GetStatus() == accountError {
				failed = append(failed, a.GetId())
			}
		}
		if len(failed) == 0 {
			return nil
		}
	}
	return fmt.Errorf("the API server could not recreate the clients of service accounts %s", strings.Join(failed, ", "))
}

// serviceAccountAttempts bounds RestoreServiceAccountClients retries.
const serviceAccountAttempts = 5

// accountOutcomes derives each restored account's new subject from the
// client Keycloak now holds, so a restart after step 5 needs no API call
// (the API server answers restore calls only in Restoring). An account whose
// expires_at has passed is expired; one without a client is in error.
func (e *RestoreEngine) accountOutcomes(ctx context.Context, run *restoreRun) ([]*pb.RestoredServiceAccount, error) {
	out := make([]*pb.RestoredServiceAccount, 0, len(run.lb.serviceAccounts.Accounts))
	now := e.Settings.now()
	for _, a := range run.lb.serviceAccounts.Accounts {
		subject, found, err := e.Keycloak.ServiceAccountSubject(ctx, a.ClientID)
		if err != nil {
			return nil, err
		}
		st := accountReady
		switch {
		case !found:
			st = accountError
		case !a.ExpiresAt.IsZero() && a.ExpiresAt.Before(now):
			st = accountExpired
		}
		out = append(out, &pb.RestoredServiceAccount{Id: a.ID, OldSubject: a.Subject, NewSubject: subject, Status: st})
	}
	return out, nil
}

func (e *RestoreEngine) restoreAccounts(ctx context.Context, run *restoreRun) ([]*pb.RestoredServiceAccount, error) {
	payload, err := json.Marshal(run.lb.serviceAccounts.Accounts)
	if err != nil {
		return nil, err
	}
	resp, err := e.Restores.RestoreServiceAccountClients(ctx, &pb.RestoreServiceAccountClientsRequest{
		RestoreId: run.r.GetMetadata().GetId(), ServiceAccountsJson: string(payload),
	})
	backup.Zero(payload)
	if err != nil {
		return nil, fmt.Errorf("restore service-account clients: %w", err)
	}
	return resp.GetServiceAccounts(), nil
}

// waitReady waits until gateway reconciliation has provisioned the restored
// gateway and it runs.
func (e *RestoreEngine) waitReady(ctx context.Context, gatewayID string) error {
	deadline := e.Settings.now().Add(e.Settings.readyTimeout())
	for {
		gw, err := e.gateway(ctx, gatewayID)
		if err == nil && gw.GetPhase() == string(gatewayhealth.PhaseRunning) {
			return nil
		}
		if e.Settings.now().After(deadline) {
			return fmt.Errorf("the gateway did not become ready within %s", e.Settings.readyTimeout())
		}
		if err := sleep(ctx, e.Settings.pollInterval()); err != nil {
			return err
		}
	}
}

// adminSpec is the bootstrap-admin identity of the restored gateway.
func (e *RestoreEngine) adminSpec(ctx context.Context, run *restoreRun) (defaultworkspace.AdminSpec, error) {
	gw, err := e.gateway(ctx, run.r.GetGatewayId())
	if err != nil {
		return defaultworkspace.AdminSpec{}, err
	}
	clientID, err := reconciler.GatewayKeycloakClientID(run.r.GetGatewayId(), gw)
	if err != nil {
		return defaultworkspace.AdminSpec{}, err
	}
	return defaultworkspace.AdminSpec{
		GatewayID: run.r.GetGatewayId(), GatewayNamespace: gw.GetNamespace(),
		Issuer: issuerOf(gw.GetOidc()), GatewayClientID: clientID,
	}, nil
}

// moveGrants moves each restored service account's workspace grants from its
// backed-up subject to the subject Keycloak assigned, then records the
// outcome with the API server (GTW-BKP-12). Adds and removes are idempotent.
func (e *RestoreEngine) moveGrants(ctx context.Context, run *restoreRun) error {
	for _, a := range run.accounts {
		if a.GetStatus() == accountError {
			return fmt.Errorf("the client of service account %s does not exist", a.GetId())
		}
	}
	moves := grantMoves(run.accounts)
	if len(moves) > 0 {
		if e.Workspaces == nil {
			return errors.New("the gateway bootstrap admin is not configured on this control plane, so the workspace grants cannot be moved")
		}
		spec, err := e.adminSpec(ctx, run)
		if err != nil {
			return err
		}
		session, err := e.Workspaces.Open(ctx, spec)
		if err != nil {
			return err
		}
		defer func() { _ = session.Close() }()
		members, err := session.ListWorkspaceMembers(ctx)
		if err != nil {
			return err
		}
		for _, m := range members {
			newSubject, ok := moves[m.Subject]
			if !ok {
				continue
			}
			if err := session.AddWorkspaceMember(ctx, m.Workspace, newSubject, m.Role); err != nil {
				return err
			}
			if err := session.RemoveWorkspaceMember(ctx, m.Workspace, m.Subject); err != nil {
				return err
			}
		}
	}
	final := make([]*pb.RestoredServiceAccount, 0, len(run.accounts))
	for _, a := range run.accounts {
		s := accountReady
		if a.GetStatus() == accountExpired {
			s = accountExpired
		}
		final = append(final, &pb.RestoredServiceAccount{Id: a.GetId(), OldSubject: a.GetOldSubject(), NewSubject: a.GetNewSubject(), Status: s})
	}
	if _, err := e.Restores.CompleteRestoredServiceAccounts(ctx, &pb.CompleteRestoredServiceAccountsRequest{
		RestoreId: run.r.GetMetadata().GetId(), ServiceAccounts: final,
	}); err != nil {
		return fmt.Errorf("complete restored service accounts: %w", err)
	}
	return nil
}

// grantMoves maps each old subject to its new subject for the restored
// accounts that are not expired and whose subject changed (GTW-BKP-12).
func grantMoves(accounts []*pb.RestoredServiceAccount) map[string]string {
	moves := map[string]string{}
	for _, a := range accounts {
		if a.GetStatus() == accountExpired || a.GetOldSubject() == "" || a.GetNewSubject() == "" || a.GetOldSubject() == a.GetNewSubject() {
			continue
		}
		moves[a.GetOldSubject()] = a.GetNewSubject()
	}
	return moves
}

// listSandboxes lists every backed-up sandbox as pending (GTW-BKP-13),
// keeping any state the record already carries.
func (e *RestoreEngine) listSandboxes(run *restoreRun) (string, error) {
	defs, err := run.lb.db.Sandboxes()
	if err != nil {
		return "", err
	}
	existing := map[string]backupcontract.Sandbox{}
	for _, s := range parseSandboxes(run.r.GetSandboxesJson()) {
		existing[s.Workspace+"/"+s.Name] = s
	}
	out := make([]backupcontract.Sandbox, 0, len(defs))
	for _, d := range defs {
		if s, ok := existing[d.Workspace+"/"+d.Name]; ok {
			out = append(out, s)
			continue
		}
		out = append(out, backupcontract.Sandbox{Workspace: d.Workspace, Name: d.Name, RebuildState: backupcontract.RebuildPending})
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func parseSandboxes(s string) []backupcontract.Sandbox {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []backupcontract.Sandbox
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil
	}
	return out
}

// failAfterReactivation fails a restore past reactivation: the record names
// the step, the hold stays, the gateway's status names the failed restore,
// and the restored service accounts move to error so normal cleanup reclaims
// their clients (GTW-BKP-11 "Restart").
func (e *RestoreEngine) failAfterReactivation(ctx context.Context, run *restoreRun, step string, cause error) error {
	r := run.r
	restoreID, gatewayID := r.GetMetadata().GetId(), r.GetGatewayId()
	e.redriveDone(restoreID)
	e.Hold.Hold(gatewayID, restoreID)
	message := fmt.Sprintf("restore failed at %s: %v; %s", step, cause, heldNote)
	var errs []error
	gatewayStatus := fmt.Sprintf("Restore %s failed at %s", restoreID, step)
	if _, err := e.Gateways.UpdateGateway(ctx, &pb.UpdateGatewayRequest{Id: gatewayID, Status: &gatewayStatus}); err != nil && status.Code(err) != codes.NotFound {
		errs = append(errs, fmt.Errorf("set gateway status: %w", err))
	}
	// The API server accepts the service-account outcomes only while the
	// restore is Restoring (SEC-RBAC-38); a restore that fails in Checking
	// has already recorded them.
	if accounts := e.errorAccounts(run); len(accounts) > 0 && r.GetPhase() == RestorePhaseRestoring {
		if _, err := e.Restores.CompleteRestoredServiceAccounts(ctx, &pb.CompleteRestoredServiceAccountsRequest{
			RestoreId: restoreID, ServiceAccounts: accounts,
		}); err != nil {
			errs = append(errs, fmt.Errorf("move restored service accounts to error: %w", err))
		}
	}
	if len(errs) > 0 {
		slog.ErrorContext(ctx, "Recording a failed restore was incomplete", "restore_id", restoreID, "gateway_id", gatewayID, "error", errors.Join(errs...))
		message += fmt.Sprintf(" (recording the failure was incomplete: %v)", errors.Join(errs...))
	}
	holds := true
	if err := e.update(ctx, r, &pb.UpdateGatewayRestoreStatusRequest{
		Phase: RestorePhaseFailed, Message: message, CompletedAt: timestamppb.New(e.Settings.now()), HoldsGateway: &holds,
	}); err != nil {
		return err
	}
	return nil
}

// errorAccounts lists the restored service accounts with status error.
func (e *RestoreEngine) errorAccounts(run *restoreRun) []*pb.RestoredServiceAccount {
	if len(run.accounts) > 0 {
		out := make([]*pb.RestoredServiceAccount, 0, len(run.accounts))
		for _, a := range run.accounts {
			out = append(out, &pb.RestoredServiceAccount{Id: a.GetId(), OldSubject: a.GetOldSubject(), NewSubject: a.GetNewSubject(), Status: accountError})
		}
		return out
	}
	if run.lb == nil {
		return nil
	}
	out := make([]*pb.RestoredServiceAccount, 0, len(run.lb.serviceAccounts.Accounts))
	for _, a := range run.lb.serviceAccounts.Accounts {
		out = append(out, &pb.RestoredServiceAccount{Id: a.ID, OldSubject: a.Subject, Status: accountError})
	}
	return out
}

// isPermanent reports whether an API error cannot succeed on retry.
func isPermanent(err error) bool {
	switch status.Code(err) {
	case codes.InvalidArgument, codes.FailedPrecondition, codes.PermissionDenied, codes.NotFound, codes.AlreadyExists:
		return true
	}
	return false
}
