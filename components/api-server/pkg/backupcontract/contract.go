// Package backupcontract holds the JSON shapes that the API server and the
// control plane exchange for gateway backup and restore
// (specs/platform/gateway-backup-restore.spec.md, GTW-BKP). Both components
// import it, so a field means the same thing on both sides. It holds no secret
// values: secrets travel only inside sealed backup items.
package backupcontract

import (
	"strconv"
	"time"
)

// FormatVersion is the manifest format_version this release writes and reads
// (GTW-BKP-05).
const FormatVersion = 1

// Item names (GTW-BKP-05).
const (
	ItemRecord          = "record"
	ItemRoleBindings    = "role-bindings"
	ItemServiceAccounts = "service-accounts"
	ItemKeycloakClients = "keycloak-clients"
	ItemJWTKey          = "jwt-key"
	ItemDatabase        = "database"
	ItemProviderSecrets = "provider-secrets"
)

// Encryption algorithm recorded per item (GTW-BKP-07).
const AlgorithmAES256GCM = "AES-256-GCM"

// Manifest is the stored manifest.json of a backup (GTW-BKP-05). The
// GatewayBackup record's manifest field holds the summary subset
// (ManifestSummary).
type Manifest struct {
	FormatVersion      int            `json:"format_version"`
	BackupID           string         `json:"backup_id"`
	GatewayID          string         `json:"gateway_id"`
	Namespace          string         `json:"namespace"`
	ClusterID          string         `json:"cluster_id"`
	DeployedBundle     string         `json:"deployed_bundle"`
	OpenShellMigration int64          `json:"openshell_migration"`
	CreatedAt          time.Time      `json:"created_at"`
	ObjectPrefix       string         `json:"object_prefix"`
	Items              []ManifestItem `json:"items"`
}

// ManifestItem describes one sealed item. WrappedKey is the item's data key
// wrapped by the controller root key, or by the agent root key for
// provider-secrets (GTW-BKP-06, GTW-BKP-07).
type ManifestItem struct {
	Name             string `json:"name"`
	Type             string `json:"type"`
	StorageKey       string `json:"storage_key"`
	Algorithm        string `json:"algorithm"`
	WrappedKey       string `json:"wrapped_key"`
	Size             int64  `json:"size"`
	SHA256           string `json:"sha256"`
	CiphertextSize   int64  `json:"ciphertext_size"`
	CiphertextSHA256 string `json:"ciphertext_sha256"`
	EntryCount       *int64 `json:"entry_count,omitempty"`
}

// ManifestSummary is what the GatewayBackup record's manifest field holds
// (GTW-BKP-01); it never includes wrapped keys.
type ManifestSummary struct {
	FormatVersion      int                   `json:"format_version"`
	DeployedBundle     string                `json:"deployed_bundle"`
	OpenShellMigration int64                 `json:"openshell_migration"`
	ObjectPrefix       string                `json:"object_prefix"`
	Items              []ManifestSummaryItem `json:"items"`
}

type ManifestSummaryItem struct {
	Name             string `json:"name"`
	Type             string `json:"type"`
	Size             int64  `json:"size"`
	SHA256           string `json:"sha256"`
	CiphertextSize   int64  `json:"ciphertext_size"`
	CiphertextSHA256 string `json:"ciphertext_sha256"`
	EntryCount       *int64 `json:"entry_count,omitempty"`
}

// ManifestKey and ItemKey return the object keys of a backup (GTW-BKP-07).
func ManifestKey(gatewayID, backupID string) string {
	return "gateways/" + gatewayID + "/" + backupID + "/manifest.json"
}

func ItemKey(gatewayID, backupID, item string) string {
	return "gateways/" + gatewayID + "/" + backupID + "/items/" + item + ".enc"
}

// ItemAAD is the additional authenticated data that binds one sealed item and
// its wrapped data key to their context (GTW-BKP-07):
// "<format_version>|<gateway_id>|<backup_id>|<item>". The item's AES-256-GCM
// ciphertext and the wrap of its data key (Key Protect "aad", or AES-256-GCM
// for the "secret" KEK) both use it, so an object or a wrapped key moved to
// another gateway, backup, or item name fails to open.
func ItemAAD(formatVersion int, gatewayID, backupID, item string) string {
	return strconv.Itoa(formatVersion) + "|" + gatewayID + "|" + backupID + "|" + item
}

// ServiceAccountItem is one entry of the service-accounts item: the API-owned
// record (from the backup snapshot) plus the Keycloak client secret the
// controller read. Sent to the API server only in
// RestoreServiceAccountClients; never stored in the API database.
type ServiceAccountItem struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Role         string    `json:"role"`
	ClientID     string    `json:"client_id"`
	ClientSecret string    `json:"client_secret"`
	Subject      string    `json:"subject"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// KeycloakClient is one entry of the keycloak-clients item (GTW-BKP-05).
type KeycloakClient struct {
	Kind         string `json:"kind"` // "gateway" or "console"
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// JWTKey is the jwt-key item: the data of Secret openshell-gateway-jwt-keys.
type JWTKey struct {
	SigningPEM []byte `json:"signing.pem"`
	PublicPEM  []byte `json:"public.pem"`
	KID        string `json:"kid"`
}

// ProviderSecretEntry is one entry of the provider-secrets item, sealed by the
// backup agent: its path under the mount and the data of its latest version.
type ProviderSecretEntry struct {
	Path string            `json:"path"`
	Data map[string]string `json:"data"`
}

// Restore checks (GTW-BKP-14).
const (
	CheckDeployed        = "deployed"
	CheckHealthy         = "healthy"
	CheckDatabase        = "database"
	CheckJWTKid          = "jwt-kid"
	CheckKeycloakClients = "keycloak-clients"
	CheckProviderSecrets = "provider-secrets"
	CheckServiceAccounts = "service-accounts"
	CheckSandboxesListed = "sandboxes-listed"
)

// Check is one entry of a GatewayRestore's checks.
type Check struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// Sandbox rebuild states (GTW-BKP-13).
const (
	RebuildPending    = "pending"
	RebuildRequested  = "requested"
	RebuildRebuilding = "rebuilding"
	RebuildRebuilt    = "rebuilt"
	RebuildFailed     = "failed"
)

// Sandbox is one entry of a GatewayRestore's sandboxes.
type Sandbox struct {
	Workspace    string `json:"workspace"`
	Name         string `json:"name"`
	RebuildState string `json:"rebuild_state"`
	Message      string `json:"message,omitempty"`
}

// KeepRequested applies an administrator's rebuild request that the control
// plane had not yet seen when it wrote next: an entry that current shows
// requested and next shows pending or failed (the states a request selects)
// stays requested. A control plane that acts on a request first moves the
// entry to rebuilding, so its own failed write is never undone (GTW-BKP-13).
// The API server applies it to every status write of a restore's sandboxes.
func KeepRequested(current, next []Sandbox) {
	requested := make(map[string]bool, len(current))
	for _, entry := range current {
		if entry.RebuildState == RebuildRequested {
			requested[entry.Workspace+"/"+entry.Name] = true
		}
	}
	for i, entry := range next {
		if !requested[entry.Workspace+"/"+entry.Name] {
			continue
		}
		if entry.RebuildState == RebuildPending || entry.RebuildState == RebuildFailed {
			next[i].RebuildState = RebuildRequested
			next[i].Message = ""
		}
	}
}

// CapabilityGatewayBackup is advertised by every controller that has a backup
// store (GTW-BKP-04) and required by restore placement (GTW-BKP-09).
const CapabilityGatewayBackup = "purpose/gateway-backup"
