// Package agent is the gateway backup agent (GTW-BKP-06): it runs as a Job in
// one gateway's namespace, reads or writes that gateway's provider secrets in
// its Vault mount, and seals or opens them under the agent root key. Plaintext
// exists only in memory; nothing here logs or returns a secret value.
package agent

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
)

// Environment variables the controller sets on the agent Job.
const (
	EnvMode                   = "HYPERSHELL_BACKUP_AGENT_MODE"
	EnvNamespace              = "HYPERSHELL_BACKUP_AGENT_NAMESPACE"
	EnvGatewayID              = "HYPERSHELL_BACKUP_AGENT_GATEWAY_ID"
	EnvRecordID               = "HYPERSHELL_BACKUP_AGENT_RECORD_ID"
	EnvClusterID              = "HYPERSHELL_BACKUP_AGENT_CLUSTER_ID"
	EnvFormatVersion          = "HYPERSHELL_BACKUP_AGENT_FORMAT_VERSION"
	EnvBackupID               = "HYPERSHELL_BACKUP_AGENT_BACKUP_ID"
	EnvItem                   = "HYPERSHELL_BACKUP_AGENT_ITEM"
	EnvVaultAddress           = "HYPERSHELL_BACKUP_AGENT_VAULT_ADDRESS"
	EnvVaultCAFile            = "HYPERSHELL_BACKUP_AGENT_VAULT_CA_FILE"
	EnvVaultAuthMount         = "HYPERSHELL_BACKUP_AGENT_VAULT_AUTH_MOUNT"
	EnvVaultRole              = "HYPERSHELL_BACKUP_AGENT_VAULT_ROLE"
	EnvVaultTokenFile         = "HYPERSHELL_BACKUP_AGENT_VAULT_TOKEN_FILE"
	EnvObjectURLFile          = "HYPERSHELL_BACKUP_AGENT_OBJECT_URL_FILE"
	EnvExpectCiphertextSize   = "HYPERSHELL_BACKUP_AGENT_EXPECT_CIPHERTEXT_SIZE"
	EnvExpectCiphertextSHA256 = "HYPERSHELL_BACKUP_AGENT_EXPECT_CIPHERTEXT_SHA256"
	EnvExpectSHA256           = "HYPERSHELL_BACKUP_AGENT_EXPECT_SHA256"
	EnvExpectEntryCount       = "HYPERSHELL_BACKUP_AGENT_EXPECT_ENTRY_COUNT"
	EnvWrappedKey             = "HYPERSHELL_BACKUP_AGENT_WRAPPED_KEY"
	EnvKEKProvider            = "HYPERSHELL_BACKUP_AGENT_KEK_PROVIDER"
	EnvKEKFile                = "HYPERSHELL_BACKUP_AGENT_KEK_FILE"
	EnvKeyProtectURL          = "HYPERSHELL_BACKUP_AGENT_KEYPROTECT_URL"
	EnvKeyProtectInstanceID   = "HYPERSHELL_BACKUP_AGENT_KEYPROTECT_INSTANCE_ID"
	EnvKeyProtectKeyID        = "HYPERSHELL_BACKUP_AGENT_KEYPROTECT_KEY_ID"
	EnvIAMTokenURL            = "HYPERSHELL_BACKUP_AGENT_IAM_TOKEN_URL"
	EnvProfileID              = "HYPERSHELL_BACKUP_AGENT_PROFILE_ID"
	EnvIAMTokenFile           = "HYPERSHELL_BACKUP_AGENT_IAM_TOKEN_FILE"
	EnvTerminationLog         = "HYPERSHELL_BACKUP_AGENT_TERMINATION_LOG"
)

// Defaults.
const (
	DefaultVaultRole      = "openshell-gateway-backup"
	DefaultVaultAuthMount = "kubernetes"
	DefaultTerminationLog = "/dev/termination-log"
	// VaultMountPrefix mirrors gateway.VaultTenantMountPrefix: a gateway's KV v2
	// mount is openshell-gw/<namespace>. Defined here so the agent binary does
	// not link the gateway provisioning package.
	VaultMountPrefix = "openshell-gw/"
	// ProviderCredentialsPath is the KV path prefix the agent copies.
	ProviderCredentialsPath = "openshell/provider-credentials/"
)

// Config is one agent run.
type Config struct {
	Mode, Namespace, GatewayID, RecordID, ClusterID string

	VaultAddress, VaultCAFile, VaultAuthMount, VaultRole, VaultTokenFile string

	ObjectURLFile string
	// Binding is the sealed item's context; its AAD binds the ciphertext and
	// the wrapped data key to the gateway, backup, and item (GTW-BKP-07).
	Binding backup.ItemBinding
	Expect  backup.AgentExpectation

	KEKProvider string
	KEKFile     string
	KeyProtect  backup.KeyProtectConfig
}

// ConfigFromEnv reads a Config and reports every missing or invalid setting.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	get := func(k string) string { return strings.TrimSpace(getenv(k)) }
	cfg := Config{
		Mode: get(EnvMode), Namespace: get(EnvNamespace), GatewayID: get(EnvGatewayID),
		RecordID: get(EnvRecordID), ClusterID: get(EnvClusterID),
		VaultAddress: get(EnvVaultAddress), VaultCAFile: get(EnvVaultCAFile),
		VaultAuthMount: get(EnvVaultAuthMount), VaultRole: get(EnvVaultRole),
		VaultTokenFile: get(EnvVaultTokenFile), ObjectURLFile: get(EnvObjectURLFile),
		KEKProvider: get(EnvKEKProvider), KEKFile: get(EnvKEKFile),
		KeyProtect: backup.KeyProtectConfig{
			URL: get(EnvKeyProtectURL), InstanceID: get(EnvKeyProtectInstanceID),
			KeyID: get(EnvKeyProtectKeyID), IAMTokenURL: get(EnvIAMTokenURL),
			ProfileID: get(EnvProfileID), TokenFile: get(EnvIAMTokenFile),
		},
	}
	if cfg.VaultRole == "" {
		cfg.VaultRole = DefaultVaultRole
	}
	if cfg.VaultAuthMount == "" {
		cfg.VaultAuthMount = DefaultVaultAuthMount
	}
	var errs []error
	require := func(name, v string) {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	if cfg.Mode != backup.AgentModeBackup && cfg.Mode != backup.AgentModeRestore {
		errs = append(errs, fmt.Errorf("%s must be %q or %q", EnvMode, backup.AgentModeBackup, backup.AgentModeRestore))
	}
	require(EnvNamespace, cfg.Namespace)
	require(EnvVaultAddress, cfg.VaultAddress)
	require(EnvVaultTokenFile, cfg.VaultTokenFile)
	require(EnvObjectURLFile, cfg.ObjectURLFile)
	cfg.Binding = backup.ItemBinding{GatewayID: cfg.GatewayID, BackupID: get(EnvBackupID), Item: get(EnvItem)}
	if n, err := strconv.Atoi(get(EnvFormatVersion)); err != nil || n <= 0 {
		errs = append(errs, fmt.Errorf("%s must be a positive integer", EnvFormatVersion))
	} else {
		cfg.Binding.FormatVersion = n
	}
	require(EnvGatewayID, cfg.GatewayID)
	require(EnvBackupID, cfg.Binding.BackupID)
	require(EnvItem, cfg.Binding.Item)
	switch cfg.KEKProvider {
	case backup.KEKProviderSecret:
		require(EnvKEKFile, cfg.KEKFile)
	case backup.KEKProviderKeyProtect:
		require(EnvKeyProtectURL, cfg.KeyProtect.URL)
		require(EnvKeyProtectInstanceID, cfg.KeyProtect.InstanceID)
		require(EnvKeyProtectKeyID, cfg.KeyProtect.KeyID)
		require(EnvIAMTokenURL, cfg.KeyProtect.IAMTokenURL)
		require(EnvProfileID, cfg.KeyProtect.ProfileID)
		require(EnvIAMTokenFile, cfg.KeyProtect.TokenFile)
	default:
		errs = append(errs, fmt.Errorf("%s must be %q or %q", EnvKEKProvider, backup.KEKProviderKeyProtect, backup.KEKProviderSecret))
	}
	if cfg.Mode == backup.AgentModeRestore {
		cfg.Expect.CiphertextSHA256 = get(EnvExpectCiphertextSHA256)
		cfg.Expect.SHA256 = get(EnvExpectSHA256)
		cfg.Expect.WrappedKey = get(EnvWrappedKey)
		require(EnvExpectCiphertextSHA256, cfg.Expect.CiphertextSHA256)
		require(EnvExpectSHA256, cfg.Expect.SHA256)
		require(EnvWrappedKey, cfg.Expect.WrappedKey)
		for _, f := range []struct {
			name string
			dst  *int64
		}{{EnvExpectCiphertextSize, &cfg.Expect.CiphertextSize}, {EnvExpectEntryCount, &cfg.Expect.EntryCount}} {
			n, err := strconv.ParseInt(get(f.name), 10, 64)
			if err != nil || n < 0 {
				errs = append(errs, fmt.Errorf("%s must be a non-negative integer", f.name))
				continue
			}
			*f.dst = n
		}
	}
	return cfg, errors.Join(errs...)
}
