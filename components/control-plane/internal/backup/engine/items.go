package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/gatewaydb"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/reconciler"
)

// controllerItems are the items the controller seals, in the order a backup
// writes them (GTW-BKP-05). provider-secrets is sealed by the agent.
var controllerItems = []string{
	backupcontract.ItemRecord,
	backupcontract.ItemRoleBindings,
	backupcontract.ItemServiceAccounts,
	backupcontract.ItemKeycloakClients,
	backupcontract.ItemJWTKey,
	backupcontract.ItemDatabase,
}

// serviceAccountsItem is the plaintext of the service-accounts item. Snapshot
// is the API-owned records exactly as GetGatewayBackupSnapshot returned them
// (no secrets), which ReactivateGateway receives; Accounts adds each client
// secret and is sent only to RestoreServiceAccountClients.
type serviceAccountsItem struct {
	Snapshot json.RawMessage                     `json:"snapshot"`
	Accounts []backupcontract.ServiceAccountItem `json:"accounts"`
}

// gatewayRecord is the part of the record item the controller reads. The
// record item itself is the snapshot's record JSON, unchanged.
type gatewayRecord struct {
	raw map[string]any
}

func parseRecord(data []byte) (*gatewayRecord, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("record is not a JSON object: %w", err)
	}
	return &gatewayRecord{raw: raw}, nil
}

func (r *gatewayRecord) str(keys ...string) string {
	for _, k := range keys {
		switch v := r.raw[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case map[string]any, []any:
			b, err := json.Marshal(v)
			if err == nil {
				return string(b)
			}
		}
	}
	return ""
}

func (r *gatewayRecord) id() string               { return r.str("id") }
func (r *gatewayRecord) namespace() string        { return r.str("namespace") }
func (r *gatewayRecord) oidc() string             { return r.str("oidc") }
func (r *gatewayRecord) targetBundle() string     { return r.str("target_bundle") }
func (r *gatewayRecord) deployedBundle() string   { return r.str("deployed_bundle") }
func (r *gatewayRecord) credentialDriver() string { return r.str("credential_driver") }

// asGateway returns the fields the shared provisioning helpers read.
func (r *gatewayRecord) asGateway() *pb.Gateway {
	gw := &pb.Gateway{Metadata: &pb.ObjectReference{Id: r.id()}, Namespace: r.namespace()}
	if v := r.oidc(); v != "" {
		gw.Oidc = &v
	}
	if v := r.str("route"); v != "" {
		gw.Route = &v
	}
	if v := r.credentialDriver(); v != "" {
		gw.CredentialDriver = &v
	}
	return gw
}

// clearTargetBundle removes a target_bundle that names another bundle, so the
// restored gateway runs this controller's bundle, and returns the note the
// restore records (GTW-BKP-10 step 5, PLAT-DATA-33).
func clearTargetBundle(recordJSON []byte, controllerBundle string) ([]byte, string, error) {
	rec, err := parseRecord(recordJSON)
	if err != nil {
		return nil, "", err
	}
	target := rec.targetBundle()
	if target == "" || target == controllerBundle {
		return recordJSON, "", nil
	}
	rec.raw["target_bundle"] = nil
	out, err := json.Marshal(rec.raw)
	if err != nil {
		return nil, "", fmt.Errorf("encode record: %w", err)
	}
	return out, fmt.Sprintf("the backup's target_bundle %s was cleared; the restored gateway runs this controller's bundle %s", target, controllerBundle), nil
}

// issuer returns the OIDC issuer stored on the gateway.
func issuerOf(oidc string) string {
	if oidc == "" {
		return ""
	}
	var cfg gateway.OIDCConfig
	if err := json.Unmarshal([]byte(oidc), &cfg); err != nil {
		return ""
	}
	return cfg.Issuer
}

// gatewayClientID resolves the gateway's Keycloak client ID exactly as
// provisioning does.
func gatewayClientID(gatewayID string, rec *gatewayRecord) (string, error) {
	return reconciler.GatewayKeycloakClientID(gatewayID, rec.asGateway())
}

// snapshotAccount is one OpenShellGatewayServiceAccount row of the snapshot.
// The API server encodes database rows, so both column and API names are
// accepted.
type snapshotAccount map[string]any

func (a snapshotAccount) str(keys ...string) string {
	for _, k := range keys {
		if v, ok := a[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// parseSnapshotAccounts reads the service-account records of a backup
// snapshot, skipping revoked and deleting accounts (GTW-BKP-05).
func parseSnapshotAccounts(data string) ([]snapshotAccount, error) {
	if strings.TrimSpace(data) == "" || data == "null" {
		return nil, nil
	}
	var rows []snapshotAccount
	if err := json.Unmarshal([]byte(data), &rows); err != nil {
		return nil, fmt.Errorf("service-account records are not a JSON array: %w", err)
	}
	out := rows[:0]
	for _, row := range rows {
		switch row.str("status") {
		case "revoking", "revoked", "deleting":
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999-07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// loadedBackup is a backup read back from the store and verified
// (GTW-BKP-10 steps 1 to 4). Plaintext lives only in this struct.
type loadedBackup struct {
	manifest        backupcontract.Manifest
	recordJSON      []byte
	record          *gatewayRecord
	roleBindings    []byte
	serviceAccounts serviceAccountsItem
	keycloakClients []backupcontract.KeycloakClient
	jwt             backupcontract.JWTKey
	db              *gatewaydb.Dump
	providerSecrets backupcontract.ManifestItem
}

// verifyError is a failed verification check, naming the check and the item
// (GTW-BKP-10).
type verifyError struct {
	check string
	item  string
	err   error
}

func (e *verifyError) Error() string {
	if e.item == "" {
		return fmt.Sprintf("%s: %v", e.check, e.err)
	}
	return fmt.Sprintf("%s of item %s: %v", e.check, e.item, e.err)
}

func (e *verifyError) Unwrap() error { return e.err }

// errBackupMissing marks a backup whose manifest does not exist.
var errBackupMissing = errors.New("incomplete backup: the manifest does not exist")

// loadBackup reads the manifest, unwraps the controller data key, and reads
// and verifies every controller-sealed item and the provider-secrets object
// (GTW-BKP-10 steps 1 to 4). It changes nothing.
func loadBackup(ctx context.Context, store backup.ObjectStore, kek backup.KEK, gatewayID, backupID string) (*loadedBackup, error) {
	manifestKey := backupcontract.ManifestKey(gatewayID, backupID)
	raw, err := store.Get(ctx, manifestKey)
	if errors.Is(err, backup.ErrObjectNotFound) {
		return nil, &verifyError{check: "manifest", err: errBackupMissing}
	}
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	lb := &loadedBackup{}
	if err := json.Unmarshal(raw, &lb.manifest); err != nil {
		return nil, &verifyError{check: "manifest", err: fmt.Errorf("manifest is not valid JSON")}
	}
	if lb.manifest.FormatVersion != backupcontract.FormatVersion {
		return nil, &verifyError{check: "manifest", err: fmt.Errorf("unsupported format_version %d (this controller reads %d)", lb.manifest.FormatVersion, backupcontract.FormatVersion)}
	}
	if lb.manifest.GatewayID != gatewayID || lb.manifest.BackupID != backupID {
		return nil, &verifyError{check: "manifest", err: fmt.Errorf("manifest names gateway %s backup %s", lb.manifest.GatewayID, lb.manifest.BackupID)}
	}
	items := map[string]backupcontract.ManifestItem{}
	for _, item := range lb.manifest.Items {
		if _, dup := items[item.Name]; dup {
			return nil, &verifyError{check: "manifest", item: item.Name, err: errors.New("item is listed more than once")}
		}
		items[item.Name] = item
	}
	// Every storage key must be the one this gateway, backup, and item name
	// derive, before any object is read or pre-signed (GTW-BKP-07): a manifest
	// cannot point the restore at another backup's objects.
	for _, name := range append(append([]string(nil), controllerItems...), backupcontract.ItemProviderSecrets) {
		item, ok := items[name]
		if !ok {
			return nil, &verifyError{check: "manifest", item: name, err: errors.New("item is missing from the manifest")}
		}
		if item.StorageKey != backupcontract.ItemKey(gatewayID, backupID, name) {
			return nil, &verifyError{check: "storage key", item: name, err: errors.New("the storage key belongs to another gateway, backup, or item")}
		}
	}
	plain := map[string][]byte{}
	for _, name := range controllerItems {
		item := items[name]
		ciphertext, err := store.Get(ctx, item.StorageKey)
		if errors.Is(err, backup.ErrObjectNotFound) {
			return nil, &verifyError{check: "object", item: name, err: errors.New("object does not exist")}
		}
		if err != nil {
			return nil, fmt.Errorf("read item %s: %w", name, err)
		}
		if err := backup.VerifyDigest("ciphertext", ciphertext, item.CiphertextSize, item.CiphertextSHA256); err != nil {
			return nil, &verifyError{check: "ciphertext", item: name, err: err}
		}
		// The item's AAD binds its ciphertext and its wrapped data key to this
		// gateway, backup, and item name (GTW-BKP-07).
		aad := backup.ItemBinding{FormatVersion: lb.manifest.FormatVersion, GatewayID: gatewayID, BackupID: backupID, Item: name}.AAD()
		key, err := kek.Unwrap(ctx, item.WrappedKey, aad)
		if err != nil {
			return nil, &verifyError{check: "unwrap data key", item: name, err: err}
		}
		p, err := backup.Open(key, ciphertext, aad)
		backup.Zero(key)
		if err != nil {
			return nil, &verifyError{check: "decrypt", item: name, err: err}
		}
		if err := backup.VerifyDigest("plaintext", p, item.Size, item.SHA256); err != nil {
			return nil, &verifyError{check: "plaintext", item: name, err: err}
		}
		plain[name] = p
	}
	ps := items[backupcontract.ItemProviderSecrets]
	psData, err := store.Get(ctx, ps.StorageKey)
	if errors.Is(err, backup.ErrObjectNotFound) {
		return nil, &verifyError{check: "object", item: ps.Name, err: errors.New("object does not exist")}
	}
	if err != nil {
		return nil, fmt.Errorf("read item %s: %w", ps.Name, err)
	}
	if err := backup.VerifyDigest("ciphertext", psData, ps.CiphertextSize, ps.CiphertextSHA256); err != nil {
		return nil, &verifyError{check: "ciphertext", item: ps.Name, err: err}
	}
	if ps.EntryCount == nil {
		return nil, &verifyError{check: "manifest", item: ps.Name, err: errors.New("entry_count is missing")}
	}
	lb.providerSecrets = ps

	lb.recordJSON = plain[backupcontract.ItemRecord]
	if lb.record, err = parseRecord(lb.recordJSON); err != nil {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemRecord, err: err}
	}
	if lb.record.id() != gatewayID {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemRecord, err: errors.New("record names another gateway")}
	}
	lb.roleBindings = plain[backupcontract.ItemRoleBindings]
	if err := json.Unmarshal(plain[backupcontract.ItemServiceAccounts], &lb.serviceAccounts); err != nil {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemServiceAccounts, err: errors.New("not valid JSON")}
	}
	if err := json.Unmarshal(plain[backupcontract.ItemKeycloakClients], &lb.keycloakClients); err != nil {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemKeycloakClients, err: errors.New("not valid JSON")}
	}
	if err := json.Unmarshal(plain[backupcontract.ItemJWTKey], &lb.jwt); err != nil {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemJWTKey, err: errors.New("not valid JSON")}
	}
	lb.db = &gatewaydb.Dump{}
	if err := json.Unmarshal(plain[backupcontract.ItemDatabase], lb.db); err != nil {
		return nil, &verifyError{check: "decode", item: backupcontract.ItemDatabase, err: errors.New("not valid JSON")}
	}
	return lb, nil
}

// clientByKind returns the backed-up Keycloak client of kind, if any.
func (lb *loadedBackup) clientByKind(kind string) (backupcontract.KeycloakClient, bool) {
	for _, c := range lb.keycloakClients {
		if c.Kind == kind {
			return c, true
		}
	}
	return backupcontract.KeycloakClient{}, false
}

// backedUpClientIDs lists every Keycloak client ID a restore recreates, plus
// the bootstrap admin, which provisioning recreates; any of them left on the
// destination blocks the restore (GTW-BKP-10 step 6).
func (lb *loadedBackup) backedUpClientIDs(gatewayID string) []string {
	var ids []string
	for _, c := range lb.keycloakClients {
		ids = append(ids, c.ClientID)
	}
	for _, a := range lb.serviceAccounts.Accounts {
		if a.ClientID != "" {
			ids = append(ids, a.ClientID)
		}
	}
	return append(ids, bootstrapAdminClientID(gatewayID))
}

// itemSummary converts manifest items to the record's summary form, which
// never includes wrapped keys (GTW-BKP-01).
func manifestSummary(m backupcontract.Manifest) backupcontract.ManifestSummary {
	s := backupcontract.ManifestSummary{
		FormatVersion:      m.FormatVersion,
		DeployedBundle:     m.DeployedBundle,
		OpenShellMigration: m.OpenShellMigration,
		ObjectPrefix:       m.ObjectPrefix,
	}
	for _, it := range m.Items {
		s.Items = append(s.Items, backupcontract.ManifestSummaryItem{
			Name: it.Name, Type: it.Type, Size: it.Size, SHA256: it.SHA256,
			CiphertextSize: it.CiphertextSize, CiphertextSHA256: it.CiphertextSHA256, EntryCount: it.EntryCount,
		})
	}
	return s
}

// objectPrefix is the storage prefix of one backup (GTW-BKP-07).
func objectPrefix(gatewayID, backupID string) string {
	return "gateways/" + gatewayID + "/" + backupID + "/"
}

func bootstrapAdminClientID(gatewayID string) string {
	return defaultworkspace.BootstrapAdminClientIDPrefix + gatewayID
}
