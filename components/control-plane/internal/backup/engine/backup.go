package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/agentjob"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Backup phases (GTW-BKP-01).
const (
	PhasePending   = "Pending"
	PhaseRunning   = "Running"
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
)

// MessageGatewayDeleted is the GTW-BKP-08 message for a gateway deleted while
// its backup runs.
const MessageGatewayDeleted = "gateway deleted during backup"

// BackupEngine runs the GatewayBackups of this controller's cluster
// (GTW-BKP-08) and deletes the objects of deleted backups (GTW-BKP-15).
type BackupEngine struct {
	Settings Settings
	Backups  pb.GatewayBackupServiceClient
	Gateways pb.GatewayServiceClient
	Cluster  Cluster
	Keycloak Keycloak
	Database Database
	Agent    Agent
}

var _ watcher.Handler[*pb.GatewayBackup] = (*BackupEngine)(nil)

// Handle reconciles one GatewayBackup event. The record is re-read, so a stale
// or duplicated event cannot rerun a finished backup (STD-RCON-01).
func (e *BackupEngine) Handle(ctx context.Context, ev watcher.Event[*pb.GatewayBackup]) error {
	if ev.Type == watcher.EventDeleted {
		return e.deleteObjects(ctx, ev.ResourceID, ev.Resource.GetGatewayId())
	}
	resp, err := e.Backups.GetGatewayBackup(ctx, &pb.GetGatewayBackupRequest{Id: ev.ResourceID})
	if status.Code(err) == codes.NotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read gateway backup %s: %w", ev.ResourceID, err)
	}
	b := resp.GetGatewayBackup()
	if b == nil || b.GetClusterId() != e.Settings.ClusterID {
		return nil
	}
	switch b.GetPhase() {
	case PhaseSucceeded, PhaseFailed:
		return nil
	}
	if e.Settings.Store == nil || e.Settings.KEK == nil {
		// GTW-BKP-04: fail without reading anything.
		return e.finish(ctx, b, PhaseFailed, e.Settings.storeNotConfigured(), nil)
	}
	// A Pending backup starts; a Running one was left by a restart and runs
	// again from the start (GTW-BKP-08, CTRL-CORE-23.01).
	return e.run(ctx, b)
}

func (e *BackupEngine) audit(ctx context.Context, b *pb.GatewayBackup, phase, outcome string) {
	backup.AuditBackup(ctx, phase, backup.AuditFields{
		ID: b.GetMetadata().GetId(), GatewayID: b.GetGatewayId(), ClusterID: b.GetClusterId(),
		CreatedBy: b.GetCreatedBy(), Outcome: outcome,
	})
}

func (e *BackupEngine) run(ctx context.Context, b *pb.GatewayBackup) error {
	id := b.GetMetadata().GetId()
	started := timestamppb.New(e.Settings.now())
	if _, err := e.Backups.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{
		Id: id, Phase: PhaseRunning, Message: "Backup running", StartedAt: started,
	}); err != nil {
		return fmt.Errorf("set backup %s running: %w", id, err)
	}
	b.StartedAt = started
	e.audit(ctx, b, PhaseRunning, "Backup running")

	// A rerun after a restart starts clean.
	if err := e.deletePrefix(ctx, b.GetGatewayId(), id); err != nil {
		return e.finish(ctx, b, PhaseFailed, "backup failed at cleanup of an earlier attempt: "+err.Error(), nil)
	}

	manifest, step, err := e.collect(ctx, b)
	if err != nil {
		message := fmt.Sprintf("backup failed at %s: %v", step, err)
		if e.gatewayGone(ctx, b.GetGatewayId()) {
			message = MessageGatewayDeleted
		}
		if cleanupErr := e.deletePrefix(ctx, b.GetGatewayId(), id); cleanupErr != nil {
			// GTW-BKP-08: a deletion failure is reported, not hidden.
			message += "; deleting the objects already written failed: " + cleanupErr.Error()
		}
		return e.finish(ctx, b, PhaseFailed, message, nil)
	}
	summary, err := json.Marshal(manifestSummary(*manifest))
	if err != nil {
		return fmt.Errorf("encode manifest summary: %w", err)
	}
	s := string(summary)
	return e.finish(ctx, b, PhaseSucceeded, "Backup succeeded", &s)
}

// collect gathers, seals, and uploads every item, then writes the manifest
// last (GTW-BKP-08). It returns the failed step's name with any error.
func (e *BackupEngine) collect(ctx context.Context, b *pb.GatewayBackup) (*backupcontract.Manifest, string, error) {
	backupID := b.GetMetadata().GetId()
	gatewayID := b.GetGatewayId()
	snap, err := e.Backups.GetGatewayBackupSnapshot(ctx, &pb.GetGatewayBackupSnapshotRequest{BackupId: backupID})
	if err != nil {
		if strings.Contains(status.Convert(err).Message(), MessageGatewayDeleted) || status.Code(err) == codes.NotFound {
			return nil, "snapshot", errors.New(MessageGatewayDeleted)
		}
		return nil, "snapshot", err
	}
	rec, err := parseRecord([]byte(snap.GetRecordJson()))
	if err != nil {
		return nil, "record", err
	}
	namespace := rec.namespace()
	if namespace == "" {
		return nil, "record", errors.New("the gateway record has no namespace")
	}
	driver, err := gateway.ParseCredentialDriver(rec.credentialDriver())
	if err != nil {
		return nil, "provider-secrets", errors.New("the gateway's credential_driver cannot be read")
	}
	if vaultBacked, _ := gateway.IsVaultBacked(rec.credentialDriver()); !vaultBacked {
		// GTW-BKP-04: the message names the driver.
		return nil, "provider-secrets", fmt.Errorf("the gateway uses credential driver %q; only Vault-backed gateways can be backed up, because provider secrets are read from the gateway's Vault mount", driver.Type)
	}
	clientID, err := gatewayClientID(gatewayID, rec)
	if err != nil {
		return nil, "keycloak-clients", err
	}

	plain := map[string][]byte{
		backupcontract.ItemRecord:       []byte(snap.GetRecordJson()),
		backupcontract.ItemRoleBindings: []byte(snap.GetRoleBindingsJson()),
	}
	defer func() {
		for _, p := range plain {
			backup.Zero(p)
		}
	}()

	jwt, err := e.Cluster.ReadJWTKey(ctx, namespace)
	if err != nil {
		return nil, "jwt-key", err
	}
	if plain[backupcontract.ItemJWTKey], err = json.Marshal(jwt); err != nil {
		return nil, "jwt-key", err
	}

	clients := []backupcontract.KeycloakClient{{Kind: "gateway", ClientID: clientID}}
	consoleID := gateway.ConsoleClientIDFor(clientID)
	consoleSecret, found, err := e.Keycloak.ConsoleClientSecret(ctx, consoleID)
	if err != nil {
		return nil, "keycloak-clients", err
	}
	if found {
		clients = append(clients, backupcontract.KeycloakClient{Kind: "console", ClientID: consoleID, ClientSecret: consoleSecret})
	}
	if plain[backupcontract.ItemKeycloakClients], err = json.Marshal(clients); err != nil {
		return nil, "keycloak-clients", err
	}

	accounts, err := parseSnapshotAccounts(snap.GetServiceAccountsJson())
	if err != nil {
		return nil, "service-accounts", err
	}
	item := serviceAccountsItem{Snapshot: json.RawMessage(nonEmptyJSON(snap.GetServiceAccountsJson())), Accounts: []backupcontract.ServiceAccountItem{}}
	for _, a := range accounts {
		accountClientID := a.str("keycloak_client_id", "client_id")
		secret, err := e.Keycloak.ServiceAccountClientSecret(ctx, a.str("keycloak_client_uuid"), accountClientID)
		if err != nil {
			return nil, "service-accounts", fmt.Errorf("service account %s: %w", a.str("id"), err)
		}
		item.Accounts = append(item.Accounts, backupcontract.ServiceAccountItem{
			ID: a.str("id"), Name: a.str("name"), Role: a.str("role"), ClientID: accountClientID,
			ClientSecret: secret, Subject: a.str("subject"), ExpiresAt: parseTime(a.str("expires_at")),
		})
	}
	if plain[backupcontract.ItemServiceAccounts], err = json.Marshal(item); err != nil {
		return nil, "service-accounts", err
	}

	dump, err := e.Database.Dump(ctx, gatewayID)
	if err != nil {
		return nil, "database", err
	}
	if plain[backupcontract.ItemDatabase], err = json.Marshal(dump); err != nil {
		return nil, "database", err
	}

	// The agent seals and uploads provider-secrets first (GTW-BKP-06).
	psItem, err := e.runAgentBackup(ctx, b, namespace)
	if err != nil {
		return nil, "provider-secrets", err
	}

	manifest := &backupcontract.Manifest{
		FormatVersion:      backupcontract.FormatVersion,
		BackupID:           backupID,
		GatewayID:          gatewayID,
		Namespace:          namespace,
		ClusterID:          b.GetClusterId(),
		DeployedBundle:     rec.deployedBundle(),
		OpenShellMigration: dump.OpenShellMigration,
		CreatedAt:          e.Settings.now().UTC(),
		ObjectPrefix:       objectPrefix(gatewayID, backupID),
	}
	for _, name := range controllerItems {
		item, err := e.sealAndPut(ctx, backup.NewItemBinding(gatewayID, backupID, name), plain[name])
		if err != nil {
			return nil, "upload", err
		}
		manifest.Items = append(manifest.Items, *item)
	}
	manifest.Items = append(manifest.Items, *psItem)

	if e.gatewayGone(ctx, gatewayID) {
		return nil, "manifest", errors.New(MessageGatewayDeleted)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, "manifest", err
	}
	// The manifest is written last: a backup is complete iff it exists.
	if err := e.Settings.Store.Put(ctx, backupcontract.ManifestKey(gatewayID, backupID), raw); err != nil {
		return nil, "manifest", err
	}
	return manifest, "", nil
}

// sealAndPut seals one controller item under its own data key, bound with its
// AAD to the gateway, backup, and item name, wraps the data key under the same
// AAD, and writes the ciphertext (GTW-BKP-07).
func (e *BackupEngine) sealAndPut(ctx context.Context, binding backup.ItemBinding, plaintext []byte) (*backupcontract.ManifestItem, error) {
	dataKey, err := backup.NewDataKey()
	if err != nil {
		return nil, err
	}
	defer backup.Zero(dataKey)
	aad := binding.AAD()
	wrapped, err := e.Settings.KEK.Wrap(ctx, dataKey, aad)
	if err != nil {
		return nil, fmt.Errorf("wrap the data key of item %s: %w", binding.Item, err)
	}
	sealed, err := backup.Seal(dataKey, plaintext, aad)
	if err != nil {
		return nil, fmt.Errorf("seal item %s: %w", binding.Item, err)
	}
	key := backupcontract.ItemKey(binding.GatewayID, binding.BackupID, binding.Item)
	if err := e.Settings.Store.Put(ctx, key, sealed.Ciphertext); err != nil {
		return nil, fmt.Errorf("write item %s: %w", binding.Item, err)
	}
	return &backupcontract.ManifestItem{
		Name: binding.Item, Type: backup.ItemContentType, StorageKey: key, Algorithm: backupcontract.AlgorithmAES256GCM,
		WrappedKey: wrapped, Size: sealed.Size, SHA256: sealed.SHA256,
		CiphertextSize: sealed.CiphertextSize, CiphertextSHA256: sealed.CiphertextSHA256,
	}, nil
}

// runAgentBackup runs the agent in backup mode and checks the uploaded object
// against its report, so an object replaced through the pre-signed URL is
// caught (GTW-BKP-06).
func (e *BackupEngine) runAgentBackup(ctx context.Context, b *pb.GatewayBackup, namespace string) (*backupcontract.ManifestItem, error) {
	key := backupcontract.ItemKey(b.GetGatewayId(), b.GetMetadata().GetId(), backupcontract.ItemProviderSecrets)
	url, err := e.Settings.Store.PresignPut(ctx, key, agentURLTTL)
	if err != nil {
		return nil, fmt.Errorf("pre-sign upload: %w", err)
	}
	report, err := e.Agent.Run(ctx, agentjob.Request{
		Mode: backup.AgentModeBackup, Namespace: namespace, GatewayID: b.GetGatewayId(),
		RecordID: b.GetMetadata().GetId(), ClusterID: b.GetClusterId(), ObjectURL: url,
		Binding: backup.NewItemBinding(b.GetGatewayId(), b.GetMetadata().GetId(), backupcontract.ItemProviderSecrets),
	})
	if err != nil {
		return nil, err
	}
	backup.AuditAgent(ctx, backup.AgentModeBackup, backup.AuditFields{
		ID: b.GetMetadata().GetId(), GatewayID: b.GetGatewayId(), ClusterID: b.GetClusterId(),
		CreatedBy: b.GetCreatedBy(), Outcome: "succeeded",
	}, report.EntryCount)
	stored, err := e.Settings.Store.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("read the uploaded object: %w", err)
	}
	if err := backup.VerifyDigest("uploaded ciphertext", stored, report.CiphertextSize, report.CiphertextSHA256); err != nil {
		return nil, err
	}
	if report.WrappedKey == "" {
		return nil, errors.New("the agent reported no wrapped data key")
	}
	count := report.EntryCount
	return &backupcontract.ManifestItem{
		Name: backupcontract.ItemProviderSecrets, Type: backup.ItemContentType, StorageKey: key,
		Algorithm: backupcontract.AlgorithmAES256GCM, WrappedKey: report.WrappedKey,
		Size: report.Size, SHA256: report.SHA256, CiphertextSize: report.CiphertextSize,
		CiphertextSHA256: report.CiphertextSHA256, EntryCount: &count,
	}, nil
}

func (e *BackupEngine) finish(ctx context.Context, b *pb.GatewayBackup, phase, message string, manifestJSON *string) error {
	req := &pb.UpdateGatewayBackupStatusRequest{
		Id: b.GetMetadata().GetId(), Phase: phase, Message: message, ManifestJson: manifestJSON,
		StartedAt: b.GetStartedAt(), CompletedAt: timestamppb.New(e.Settings.now()),
	}
	if _, err := e.Backups.UpdateGatewayBackupStatus(ctx, req); err != nil {
		return fmt.Errorf("set backup %s %s: %w", b.GetMetadata().GetId(), phase, err)
	}
	e.audit(ctx, b, phase, message)
	return nil
}

// gatewayGone reports whether the gateway no longer exists; a failed lookup
// counts as present so a transient error does not mislabel the failure.
func (e *BackupEngine) gatewayGone(ctx context.Context, gatewayID string) bool {
	_, err := e.Gateways.GetGateway(ctx, &pb.GetGatewayRequest{Id: gatewayID})
	return status.Code(err) == codes.NotFound
}

// deleteObjects deletes a deleted backup's objects (GTW-BKP-15). It returns an
// error so the queue retries until they are gone; the failure is logged with
// the backup ID. A delete event without a payload is resolved by scanning for
// the backup ID, because the object prefix needs the gateway ID.
func (e *BackupEngine) deleteObjects(ctx context.Context, backupID, gatewayID string) error {
	if e.Settings.Store == nil {
		return nil
	}
	var err error
	if gatewayID != "" {
		err = e.deletePrefix(ctx, gatewayID, backupID)
	} else {
		err = e.deleteByScan(ctx, backupID)
	}
	if err != nil {
		slog.ErrorContext(ctx, "Deleting a deleted gateway backup's objects failed; retrying", "backup_id", backupID, "error", err)
		return fmt.Errorf("delete objects of backup %s: %w", backupID, err)
	}
	slog.InfoContext(ctx, "Deleted a deleted gateway backup's objects", "backup_id", backupID, "gateway_id", gatewayID)
	return nil
}

func (e *BackupEngine) deletePrefix(ctx context.Context, gatewayID, backupID string) error {
	keys, err := e.Settings.Store.List(ctx, objectPrefix(gatewayID, backupID))
	if err != nil {
		return err
	}
	return deleteKeys(ctx, e.Settings.Store, keys)
}

func (e *BackupEngine) deleteByScan(ctx context.Context, backupID string) error {
	keys, err := e.Settings.Store.List(ctx, "gateways/")
	if err != nil {
		return err
	}
	var mine []string
	for _, k := range keys {
		if strings.Contains(k, "/"+backupID+"/") {
			mine = append(mine, k)
		}
	}
	return deleteKeys(ctx, e.Settings.Store, mine)
}

// deleteKeys deletes the manifest first and the item objects only after it is
// gone, so a partial deletion never leaves a complete-looking backup and a
// backup with a manifest is always whole: a restore's sandbox rebuild treats a
// missing manifest as a deleted backup (GTW-BKP-13, GTW-BKP-15). It collects
// every item failure.
func deleteKeys(ctx context.Context, store backup.ObjectStore, keys []string) error {
	var manifests, items []string
	for _, k := range keys {
		if strings.HasSuffix(k, "/manifest.json") {
			manifests = append(manifests, k)
		} else {
			items = append(items, k)
		}
	}
	for _, k := range manifests {
		if err := store.Delete(ctx, k); err != nil {
			return fmt.Errorf("delete %s: %w", k, err)
		}
	}
	var errs []error
	for _, k := range items {
		if err := store.Delete(ctx, k); err != nil {
			errs = append(errs, fmt.Errorf("delete %s: %w", k, err))
		}
	}
	return errors.Join(errs...)
}

func nonEmptyJSON(s string) string {
	if strings.TrimSpace(s) == "" {
		return "[]"
	}
	return s
}
