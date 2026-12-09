package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
)

// Vault is the KV v2 surface of one gateway's mount.
type Vault interface {
	// List returns the keys under path (KV v2 metadata LIST); folder keys end in "/".
	List(ctx context.Context, path string) ([]string, error)
	// Read returns the data of the latest version of path.
	Read(ctx context.Context, path string) (map[string]any, error)
	// Write stores data as a new version of path.
	Write(ctx context.Context, path string, data map[string]string) error
}

// Transfer moves the sealed object through a pre-signed URL.
type Transfer interface {
	Get(ctx context.Context, url string) ([]byte, error)
	Put(ctx context.Context, url string, data []byte) error
}

// Failed checks reported in AgentReport.FailedCheck.
const (
	CheckVaultLogin       = "vault login"
	CheckVaultRead        = "vault read"
	CheckVaultWrite       = "vault write"
	CheckDownload         = "download"
	CheckUpload           = "upload"
	CheckCiphertextSize   = "ciphertext size"
	CheckCiphertextSHA256 = "ciphertext sha256"
	CheckUnwrap           = "unwrap data key"
	CheckWrap             = "wrap data key"
	CheckGCMTag           = "gcm tag"
	CheckPlaintextSHA256  = "plaintext sha256"
	CheckEntryCount       = "entry count"
	CheckConfig           = "configuration"
)

func fail(r backup.AgentReport, check string, err error) (backup.AgentReport, error) {
	r.FailedCheck = check
	r.Error = err.Error()
	return r, fmt.Errorf("%s: %w", check, err)
}

// collect lists every entry under ProviderCredentialsPath, recursively.
func collect(ctx context.Context, v Vault) ([]backupcontract.ProviderSecretEntry, error) {
	var entries []backupcontract.ProviderSecretEntry
	var walk func(prefix string) error
	walk = func(prefix string) error {
		keys, err := v.List(ctx, prefix)
		if err != nil {
			return fmt.Errorf("list %s: %w", prefix, err)
		}
		for _, k := range keys {
			p := prefix + k
			if strings.HasSuffix(k, "/") {
				if err := walk(p); err != nil {
					return err
				}
				continue
			}
			raw, err := v.Read(ctx, p)
			if err != nil {
				return fmt.Errorf("read %s: %w", p, err)
			}
			data := make(map[string]string, len(raw))
			for field, value := range raw {
				s, ok := value.(string)
				if !ok {
					return fmt.Errorf("entry %s field %q is not a string value", p, field)
				}
				data[field] = s
			}
			entries = append(entries, backupcontract.ProviderSecretEntry{Path: p, Data: data})
		}
		return nil
	}
	if err := walk(ProviderCredentialsPath); err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

// Backup reads every provider secret, seals the list under a fresh data key
// wrapped by the agent root key, both bound to binding's AAD, and uploads the
// ciphertext (GTW-BKP-06 step 2, GTW-BKP-07).
func Backup(ctx context.Context, v Vault, t Transfer, kek backup.KEK, objectURL string, binding backup.ItemBinding) (backup.AgentReport, error) {
	report := backup.AgentReport{Mode: backup.AgentModeBackup}
	if err := binding.Validate(); err != nil {
		return fail(report, CheckConfig, err)
	}
	aad := binding.AAD()
	entries, err := collect(ctx, v)
	if err != nil {
		return fail(report, CheckVaultRead, err)
	}
	if entries == nil {
		entries = []backupcontract.ProviderSecretEntry{}
	}
	plaintext, err := json.Marshal(entries)
	if err != nil {
		return fail(report, CheckVaultRead, fmt.Errorf("serialize entries"))
	}
	defer backup.Zero(plaintext)
	dataKey, err := backup.NewDataKey()
	if err != nil {
		return fail(report, CheckWrap, err)
	}
	defer backup.Zero(dataKey)
	sealed, err := backup.Seal(dataKey, plaintext, aad)
	if err != nil {
		return fail(report, CheckWrap, err)
	}
	wrapped, err := kek.Wrap(ctx, dataKey, aad)
	if err != nil {
		return fail(report, CheckWrap, err)
	}
	if err := t.Put(ctx, objectURL, sealed.Ciphertext); err != nil {
		return fail(report, CheckUpload, err)
	}
	report.EntryCount = int64(len(entries))
	report.Size = sealed.Size
	report.SHA256 = sealed.SHA256
	report.CiphertextSize = sealed.CiphertextSize
	report.CiphertextSHA256 = sealed.CiphertextSHA256
	report.WrappedKey = wrapped
	return report, nil
}

// Restore downloads and verifies the sealed object completely before it writes
// any entry (GTW-BKP-06 step 3). The data key and the ciphertext open only
// under binding's AAD, so an object of another gateway, backup, or item fails
// the unwrap or the GCM tag. Any mismatch writes nothing.
func Restore(ctx context.Context, v Vault, t Transfer, kek backup.KEK, objectURL string, binding backup.ItemBinding, exp backup.AgentExpectation) (backup.AgentReport, error) {
	report := backup.AgentReport{Mode: backup.AgentModeRestore}
	if err := binding.Validate(); err != nil {
		return fail(report, CheckConfig, err)
	}
	aad := binding.AAD()
	ciphertext, err := t.Get(ctx, objectURL)
	if err != nil {
		return fail(report, CheckDownload, err)
	}
	if int64(len(ciphertext)) != exp.CiphertextSize {
		return fail(report, CheckCiphertextSize, fmt.Errorf("%w: ciphertext size does not match the manifest", backup.ErrIntegrity))
	}
	if backup.SHA256Hex(ciphertext) != exp.CiphertextSHA256 {
		return fail(report, CheckCiphertextSHA256, fmt.Errorf("%w: ciphertext sha256 does not match the manifest", backup.ErrIntegrity))
	}
	dataKey, err := kek.Unwrap(ctx, exp.WrappedKey, aad)
	if err != nil {
		return fail(report, CheckUnwrap, err)
	}
	defer backup.Zero(dataKey)
	plaintext, err := backup.Open(dataKey, ciphertext, aad)
	if err != nil {
		return fail(report, CheckGCMTag, err)
	}
	defer backup.Zero(plaintext)
	if backup.SHA256Hex(plaintext) != exp.SHA256 {
		return fail(report, CheckPlaintextSHA256, fmt.Errorf("%w: plaintext sha256 does not match the manifest", backup.ErrIntegrity))
	}
	var entries []backupcontract.ProviderSecretEntry
	if err := json.Unmarshal(plaintext, &entries); err != nil {
		return fail(report, CheckEntryCount, fmt.Errorf("%w: entries cannot be decoded", backup.ErrIntegrity))
	}
	report.EntryCount = int64(len(entries))
	if report.EntryCount != exp.EntryCount {
		return fail(report, CheckEntryCount, fmt.Errorf("%w: %d entries, manifest says %d", backup.ErrIntegrity, report.EntryCount, exp.EntryCount))
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Path, ProviderCredentialsPath) || strings.Contains(e.Path, "..") {
			return fail(report, CheckVaultWrite, fmt.Errorf("entry path %q is outside %s", e.Path, ProviderCredentialsPath))
		}
	}
	for _, e := range entries {
		if err := v.Write(ctx, e.Path, e.Data); err != nil {
			return fail(report, CheckVaultWrite, fmt.Errorf("write %s: %w", e.Path, err))
		}
		report.EntriesWritten++
	}
	return report, nil
}

// Run executes one agent run with production dependencies.
func Run(ctx context.Context, cfg Config) (backup.AgentReport, error) {
	report := backup.AgentReport{Mode: cfg.Mode}
	urlBytes, err := os.ReadFile(cfg.ObjectURLFile)
	if err != nil {
		return fail(report, CheckConfig, fmt.Errorf("read object URL file"))
	}
	objectURL := strings.TrimSpace(string(urlBytes))
	var kek backup.KEK
	switch cfg.KEKProvider {
	case backup.KEKProviderSecret:
		key, err := backup.ReadKEKFile(cfg.KEKFile)
		if err != nil {
			return fail(report, CheckConfig, err)
		}
		kek = backup.NewStaticKEK(key)
		backup.Zero(key)
	case backup.KEKProviderKeyProtect:
		kek = backup.NewKeyProtectKEK(cfg.KeyProtect)
	default:
		return fail(report, CheckConfig, fmt.Errorf("unknown KEK provider %q", cfg.KEKProvider))
	}
	vault, err := NewVaultClient(ctx, VaultClientConfig{
		Address: cfg.VaultAddress, CAFile: cfg.VaultCAFile, AuthMount: cfg.VaultAuthMount,
		Role: cfg.VaultRole, TokenFile: cfg.VaultTokenFile, Mount: VaultMountPrefix + cfg.Namespace,
	})
	if err != nil {
		return fail(report, CheckVaultLogin, err)
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = vault.RevokeSelf(rctx)
	}()
	transfer := NewHTTPTransfer(2 * time.Minute)
	if cfg.Mode == backup.AgentModeRestore {
		return Restore(ctx, vault, transfer, kek, objectURL, cfg.Binding, cfg.Expect)
	}
	return Backup(ctx, vault, transfer, kek, objectURL, cfg.Binding)
}
