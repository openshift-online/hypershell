package backup

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
)

type configFixture struct {
	env  map[string]string
	caps []string
}

func newFixture(t *testing.T, provider string) configFixture {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "store")
	kek := filepath.Join(root, "kek")
	agent := filepath.Join(root, "agent")
	for _, d := range []string{store, kek, agent} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(store, StoreAccessKeyIDFile), []byte("ak"), 0o600)
	_ = os.WriteFile(filepath.Join(store, StoreSecretAccessKeyFile), []byte("sk"), 0o600)
	_ = os.WriteFile(filepath.Join(kek, KEKFileName), []byte(testKEK(1)), 0o600)
	_ = os.WriteFile(filepath.Join(agent, KEKFileName), []byte(testKEK(2)), 0o600)
	token := filepath.Join(root, "iam-token")
	_ = os.WriteFile(token, []byte("jwt"), 0o600)
	env := map[string]string{
		EnvStoreBucket:         "hypershell-backups",
		EnvStoreEndpoint:       "https://s3.us-east.cloud-object-storage.appdomain.cloud",
		EnvStoreRegion:         "us-east",
		EnvKEKProvider:         provider,
		EnvAgentEgressCIDRs:    "10.0.0.0/8, 166.8.0.0/14",
		EnvStoreCredentialsDir: store,
		EnvKEKDir:              kek,
		EnvAgentKEKDir:         agent,
		EnvIAMTokenFile:        token,
	}
	if provider == KEKProviderKeyProtect {
		env[EnvKeyProtectURL] = "https://private.us-east.kms.cloud.ibm.com"
		env[EnvKeyProtectInstanceID] = "inst"
		env[EnvKeyProtectKeyID] = "ctrl-key"
		env[EnvAgentKeyProtectKeyID] = "agent-key"
		env[EnvIAMTokenURL] = "https://private.iam.cloud.ibm.com/identity/token"
		env[EnvControllerProfileID] = "Profile-c"
		env[EnvAgentProfileID] = "Profile-a"
	}
	return configFixture{env: env, caps: []string{"provider/ibm", backupcontract.CapabilityGatewayBackup}}
}

// testKEK is a base64 KEK file whose bytes are all seed.
func testKEK(seed byte) string {
	key := make([]byte, DataKeySize)
	for i := range key {
		key[i] = seed
	}
	return base64.StdEncoding.EncodeToString(key)
}

func (f configFixture) load() (*Config, error) {
	return LoadConfig(func(k string) string { return f.env[k] }, f.caps)
}

func TestLoadConfigValid(t *testing.T) {
	for _, provider := range []string{KEKProviderSecret, KEKProviderKeyProtect} {
		cfg, err := newFixture(t, provider).load()
		if err != nil {
			t.Fatalf("%s: %v", provider, err)
		}
		if !cfg.Enabled() || len(cfg.AgentEgressCIDRs) != 2 || cfg.KEKProvider != provider {
			t.Fatalf("%s: unexpected config %+v", provider, cfg)
		}
	}
}

func TestLoadConfigNoStore(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" }, []string{"provider/ibm"})
	if err != nil || cfg.Enabled() || cfg.StoreCredentialsDir != DefaultStoreCredentialsDir {
		t.Fatalf("got %+v %v", cfg, err)
	}
}

// Verifies: GTW-BKP-04.02
func TestLoadConfigMissingKeyProtectKey(t *testing.T) {
	f := newFixture(t, KEKProviderKeyProtect)
	delete(f.env, EnvKeyProtectKeyID)
	_, err := f.load()
	if err == nil || !strings.Contains(err.Error(), EnvKeyProtectKeyID) {
		t.Fatalf("expected error naming %s, got %v", EnvKeyProtectKeyID, err)
	}
}

func TestLoadConfigNamesEveryProblem(t *testing.T) {
	f := newFixture(t, KEKProviderKeyProtect)
	delete(f.env, EnvStoreRegion)
	delete(f.env, EnvAgentProfileID)
	f.env[EnvStoreEndpoint] = "s3.example"
	f.env[EnvAgentEgressCIDRs] = "10.0.0.0/8,not-a-cidr"
	_, err := f.load()
	if err == nil {
		t.Fatal("expected error")
	}
	for _, name := range []string{EnvStoreRegion, EnvAgentProfileID, EnvStoreEndpoint, EnvAgentEgressCIDRs} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %s: %v", name, err)
		}
	}
}

func TestLoadConfigCapabilityMismatch(t *testing.T) {
	f := newFixture(t, KEKProviderSecret)
	f.caps = []string{"provider/ibm"}
	if _, err := f.load(); err == nil || !strings.Contains(err.Error(), EnvCapabilities) {
		t.Fatalf("bucket without capability: %v", err)
	}
	_, err := LoadConfig(func(string) string { return "" }, []string{backupcontract.CapabilityGatewayBackup})
	if err == nil || !strings.Contains(err.Error(), EnvStoreBucket) {
		t.Fatalf("capability without bucket: %v", err)
	}
}

func TestLoadConfigSecretModeFiles(t *testing.T) {
	f := newFixture(t, KEKProviderSecret)
	_ = os.WriteFile(filepath.Join(f.env[EnvAgentKEKDir], KEKFileName), []byte("c2hvcnQ="), 0o600)
	_ = os.Remove(filepath.Join(f.env[EnvStoreCredentialsDir], StoreSecretAccessKeyFile))
	_, err := f.load()
	if err == nil || !strings.Contains(err.Error(), "hypershell-backup-agent-kek") || !strings.Contains(err.Error(), "hypershell-backup-store") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "c2hvcnQ=") {
		t.Fatal("error leaked key material")
	}
	f.env[EnvKEKProvider] = "vault"
	if _, err := f.load(); err == nil || !strings.Contains(err.Error(), EnvKEKProvider) {
		t.Fatalf("invalid provider: %v", err)
	}
}

// In secret mode the controller and the agent each need their own key: with
// one shared key the controller could unwrap provider-secrets data keys.
func TestLoadConfigSecretModeRejectsASharedKEK(t *testing.T) {
	f := newFixture(t, KEKProviderSecret)
	shared := testKEK(7)
	_ = os.WriteFile(filepath.Join(f.env[EnvKEKDir], KEKFileName), []byte(shared), 0o600)
	_ = os.WriteFile(filepath.Join(f.env[EnvAgentKEKDir], KEKFileName), []byte(shared+"\n"), 0o600)
	_, err := f.load()
	if err == nil || !strings.Contains(err.Error(), "must hold different keys") {
		t.Fatalf("shared KEK: %v", err)
	}
	if strings.Contains(err.Error(), shared) {
		t.Fatal("error leaked key material")
	}
}
