package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/backupfake"
)

type fakeVault struct {
	mu      sync.Mutex
	data    map[string]map[string]any
	written map[string]map[string]string
	failAt  string
}

func newFakeVault(entries map[string]map[string]any) *fakeVault {
	return &fakeVault{data: entries, written: map[string]map[string]string{}}
}

func (f *fakeVault) List(_ context.Context, prefix string) ([]string, error) {
	seen := map[string]bool{}
	var keys []string
	for p := range f.data {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		k := rest
		if i := strings.Index(rest, "/"); i >= 0 {
			k = rest[:i+1]
		}
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func (f *fakeVault) Read(_ context.Context, p string) (map[string]any, error) {
	return f.data[p], nil
}

func (f *fakeVault) Write(_ context.Context, p string, d map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p == f.failAt {
		return errors.New("denied")
	}
	f.written[p] = d
	return nil
}

type fakeTransfer struct{ objects map[string][]byte }

func (t *fakeTransfer) Get(_ context.Context, u string) ([]byte, error) {
	d, ok := t.objects[u]
	if !ok {
		return nil, errors.New("download: HTTP 404")
	}
	return append([]byte(nil), d...), nil
}

func (t *fakeTransfer) Put(_ context.Context, u string, d []byte) error {
	t.objects[u] = append([]byte(nil), d...)
	return nil
}

func threeSecrets() map[string]map[string]any {
	return map[string]map[string]any{
		"openshell/provider-credentials/github":           {"token": "ghp-SECRET-1"},
		"openshell/provider-credentials/team/a/anthropic": {"api_key": "sk-SECRET-2"},
		"openshell/provider-credentials/team/b":           {"user": "u", "password": "SECRET-3"},
	}
}

// testBinding is the context the agent tests seal provider-secrets in.
var testBinding = backup.NewItemBinding("gw-1", "bk-1", backupcontract.ItemProviderSecrets)

func expectationOf(r backup.AgentReport) backup.AgentExpectation {
	return backup.AgentExpectation{CiphertextSize: r.CiphertextSize, CiphertextSHA256: r.CiphertextSHA256, SHA256: r.SHA256, EntryCount: r.EntryCount, WrappedKey: r.WrappedKey}
}

// Verifies: GTW-BKP-05.02
func TestBackupSealsThreeEntries(t *testing.T) {
	ctx := context.Background()
	v := newFakeVault(threeSecrets())
	tr := &fakeTransfer{objects: map[string][]byte{}}
	kek := backupfake.KEK(7)
	report, err := Backup(ctx, v, tr, kek, "u", testBinding)
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if report.EntryCount != 3 || report.FailedCheck != "" || report.WrappedKey == "" {
		t.Fatalf("unexpected report %+v", report)
	}
	obj := tr.objects["u"]
	if int64(len(obj)) != report.CiphertextSize || backup.SHA256Hex(obj) != report.CiphertextSHA256 {
		t.Fatal("report digests do not match the uploaded object")
	}
	for _, s := range []string{"SECRET-1", "SECRET-2", "SECRET-3", "provider-credentials"} {
		if bytes.Contains(obj, []byte(s)) {
			t.Fatalf("uploaded object contains plaintext %q", s)
		}
	}
	raw, _ := json.Marshal(report)
	if bytes.Contains(raw, []byte("SECRET")) {
		t.Fatal("report contains secret material")
	}
	key, err := kek.Unwrap(ctx, report.WrappedKey, testBinding.AAD())
	if err != nil {
		t.Fatal(err)
	}
	plain, err := backup.Open(key, obj, testBinding.AAD())
	if err != nil {
		t.Fatal(err)
	}
	var entries []backupcontract.ProviderSecretEntry
	if err := json.Unmarshal(plain, &entries); err != nil {
		t.Fatal(err)
	}
	if entries[0].Path != "openshell/provider-credentials/github" || entries[2].Path != "openshell/provider-credentials/team/b" {
		t.Fatalf("entries not sorted by path: %v", entries)
	}
}

func TestRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	tr := &fakeTransfer{objects: map[string][]byte{}}
	kek := backupfake.KEK(7)
	report, err := Backup(ctx, newFakeVault(threeSecrets()), tr, kek, "u", testBinding)
	if err != nil {
		t.Fatal(err)
	}
	dst := newFakeVault(nil)
	got, err := Restore(ctx, dst, tr, kek, "u", testBinding, expectationOf(report))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got.EntriesWritten != 3 || len(dst.written) != 3 || dst.written["openshell/provider-credentials/team/b"]["password"] != "SECRET-3" {
		t.Fatalf("unexpected restore %+v %v", got, dst.written)
	}
}

// Verifies: GTW-BKP-06.03
func TestRestoreVerifiesBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	kek := backupfake.KEK(7)
	cases := []struct {
		name   string
		mutate func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK
		check  string
	}{
		{"tampered ciphertext", func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK {
			tr.objects["u"][20] ^= 0xff
			return kek
		}, CheckCiphertextSHA256},
		{"truncated ciphertext", func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK {
			tr.objects["u"] = tr.objects["u"][:10]
			return kek
		}, CheckCiphertextSize},
		{"tampered and re-hashed ciphertext", func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK {
			tr.objects["u"][20] ^= 0xff
			exp.CiphertextSHA256 = backup.SHA256Hex(tr.objects["u"])
			return kek
		}, CheckGCMTag},
		{"wrong root key", func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK {
			return backupfake.KEK(9)
		}, CheckUnwrap},
		{"plaintext sha mismatch", func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK {
			exp.SHA256 = strings.Repeat("0", 64)
			return kek
		}, CheckPlaintextSHA256},
		{"entry count mismatch", func(tr *fakeTransfer, exp *backup.AgentExpectation) backup.KEK {
			exp.EntryCount = 4
			return kek
		}, CheckEntryCount},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &fakeTransfer{objects: map[string][]byte{}}
			report, err := Backup(ctx, newFakeVault(threeSecrets()), tr, kek, "u", testBinding)
			if err != nil {
				t.Fatal(err)
			}
			exp := expectationOf(report)
			k := tc.mutate(tr, &exp)
			dst := newFakeVault(nil)
			got, err := Restore(ctx, dst, tr, k, "u", testBinding, exp)
			if err == nil {
				t.Fatal("restore succeeded on a failed check")
			}
			if got.FailedCheck != tc.check {
				t.Fatalf("failed check = %q, want %q", got.FailedCheck, tc.check)
			}
			if len(dst.written) != 0 || got.EntriesWritten != 0 {
				t.Fatalf("restore wrote %d entries after a failed check", len(dst.written))
			}
		})
	}
}

// Verifies: GTW-BKP-06.03
// A provider-secrets object (with its wrapped key and digests) taken from
// another gateway, another backup, or another item name does not open: the
// unwrap fails under the restore's own AAD and nothing is written.
func TestRestoreRejectsAnObjectFromAnotherContext(t *testing.T) {
	ctx := context.Background()
	kek := backupfake.KEK(7)
	tr := &fakeTransfer{objects: map[string][]byte{}}
	report, err := Backup(ctx, newFakeVault(threeSecrets()), tr, kek, "u", testBinding)
	if err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string]backup.ItemBinding{
		"other gateway": backup.NewItemBinding("gw-2", "bk-1", backupcontract.ItemProviderSecrets),
		"other backup":  backup.NewItemBinding("gw-1", "bk-2", backupcontract.ItemProviderSecrets),
		"other item":    backup.NewItemBinding("gw-1", "bk-1", backupcontract.ItemDatabase),
	} {
		dst := newFakeVault(nil)
		got, err := Restore(ctx, dst, tr, kek, "u", other, expectationOf(report))
		if err == nil || (got.FailedCheck != CheckUnwrap && got.FailedCheck != CheckGCMTag) {
			t.Fatalf("%s: restore = %+v, %v; want a failed unwrap or GCM tag", name, got, err)
		}
		if len(dst.written) != 0 {
			t.Fatalf("%s: restore wrote %d entries", name, len(dst.written))
		}
	}
}

func TestRestoreReportsPartialWrite(t *testing.T) {
	ctx := context.Background()
	kek := backupfake.KEK(7)
	tr := &fakeTransfer{objects: map[string][]byte{}}
	report, _ := Backup(ctx, newFakeVault(threeSecrets()), tr, kek, "u", testBinding)
	dst := newFakeVault(nil)
	dst.failAt = "openshell/provider-credentials/team/a/anthropic"
	got, err := Restore(ctx, dst, tr, kek, "u", testBinding, expectationOf(report))
	if err == nil || got.FailedCheck != CheckVaultWrite || got.EntriesWritten != 1 {
		t.Fatalf("unexpected %+v %v", got, err)
	}
	if strings.Contains(got.Error, "SECRET") {
		t.Fatal("error leaks a secret")
	}
}

func TestBackupRejectsNonStringValue(t *testing.T) {
	v := newFakeVault(map[string]map[string]any{"openshell/provider-credentials/x": {"n": 3.0, "s": "SECRET"}})
	got, err := Backup(context.Background(), v, &fakeTransfer{objects: map[string][]byte{}}, backupfake.KEK(1), "u", testBinding)
	if err == nil || got.FailedCheck != CheckVaultRead || !strings.Contains(got.Error, "openshell/provider-credentials/x") || strings.Contains(got.Error, "SECRET") {
		t.Fatalf("unexpected %+v %v", got, err)
	}
}

func TestVaultClientHTTP(t *testing.T) {
	stored := map[string]map[string]any{
		"openshell/provider-credentials/a":   {"k": "SECRET-a"},
		"openshell/provider-credentials/d/b": {"k": "SECRET-b"},
	}
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/kubernetes/login" && r.Header.Get("X-Vault-Token") != "tok" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mount := "/v1/openshell-gw/openshell-aaaa/"
		switch {
		case r.URL.Path == "/v1/auth/kubernetes/login":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["role"] != "openshell-gateway-backup" || body["jwt"] != "jwt-value" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"auth":{"client_token":"tok"}}`))
		case r.URL.Path == "/v1/auth/token/revoke-self":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Query().Get("list") == "true":
			switch strings.TrimPrefix(r.URL.Path, mount+"metadata/") {
			case "openshell/provider-credentials/":
				_, _ = w.Write([]byte(`{"data":{"keys":["a","d/"]}}`))
			case "openshell/provider-credentials/d/":
				_, _ = w.Write([]byte(`{"data":{"keys":["b"]}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, mount+"data/"):
			d := stored[strings.TrimPrefix(r.URL.Path, mount+"data/")]
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": d}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, mount+"data/"):
			writes = append(writes, strings.TrimPrefix(r.URL.Path, mount+"data/"))
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("jwt-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	c, err := NewVaultClient(ctx, VaultClientConfig{Address: srv.URL, AuthMount: "kubernetes", Role: DefaultVaultRole, TokenFile: tokenFile, Mount: VaultMountPrefix + "openshell-aaaa", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	entries, err := collect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[1].Path != "openshell/provider-credentials/d/b" || entries[1].Data["k"] != "SECRET-b" {
		t.Fatalf("entries %+v", entries)
	}
	if err := c.Write(ctx, "openshell/provider-credentials/a", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 1 {
		t.Fatal("write not sent")
	}
	if err := c.RevokeSelf(ctx); err != nil {
		t.Fatal(err)
	}
	stored["openshell/provider-credentials/a"] = map[string]any{"k": map[string]any{"nested": true}}
	if _, err := collect(ctx, c); err == nil || !strings.Contains(err.Error(), "openshell/provider-credentials/a") {
		t.Fatalf("non-string value not rejected: %v", err)
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := map[string]string{
		EnvMode: "restore", EnvNamespace: "openshell-a", EnvVaultAddress: "https://v", EnvVaultTokenFile: "/t",
		EnvGatewayID: "gw-1", EnvBackupID: "bk-1", EnvItem: "provider-secrets", EnvFormatVersion: "2",
		EnvObjectURLFile: "/u", EnvKEKProvider: "secret", EnvKEKFile: "/k",
		EnvExpectCiphertextSize: "10", EnvExpectCiphertextSHA256: "aa", EnvExpectSHA256: "bb", EnvExpectEntryCount: "3", EnvWrappedKey: "w",
	}
	cfg, err := ConfigFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VaultRole != DefaultVaultRole || cfg.VaultAuthMount != "kubernetes" || cfg.Expect.EntryCount != 3 || cfg.Expect.CiphertextSize != 10 {
		t.Fatalf("cfg %+v", cfg)
	}
	if cfg.Binding != testBinding {
		t.Fatalf("binding = %+v, want %+v", cfg.Binding, testBinding)
	}
	env[EnvKEKProvider] = "keyprotect"
	delete(env, EnvExpectEntryCount)
	delete(env, EnvBackupID)
	_, err = ConfigFromEnv(func(k string) string { return env[k] })
	for _, name := range []string{EnvKeyProtectKeyID, EnvProfileID, EnvExpectEntryCount, EnvBackupID} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("missing %s not reported: %v", name, err)
		}
	}
}
