package config

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLoadPlatformServiceAccountIdentitySettings covers the settings of the
// per-account identity reconciler (PLAT-PSA-29): defaults, valid values, and a
// startup error naming each setting that breaks its rule.
// Verifies: PLAT-PSA-29.18
func TestLoadPlatformServiceAccountIdentitySettings(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE", "")
		t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL", "")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.PlatformServiceAccountNamespace != "" {
			t.Fatalf("namespace = %q, want empty", cfg.PlatformServiceAccountNamespace)
		}
		if cfg.PlatformServiceAccountResyncInterval != 10*time.Minute {
			t.Fatalf("resync = %v, want 10m", cfg.PlatformServiceAccountResyncInterval)
		}
	})
	t.Run("valid", func(t *testing.T) {
		for _, interval := range []string{"1m", "1h", "15m"} {
			setRequiredEnv(t)
			t.Setenv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS", "0.0.0.0:9443")
			t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE", "hypershell-psa")
			t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL", interval)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load(%s): %v", interval, err)
			}
			want, _ := time.ParseDuration(interval)
			if cfg.PlatformServiceAccountNamespace != "hypershell-psa" || cfg.PlatformServiceAccountResyncInterval != want {
				t.Fatalf("got %q %v", cfg.PlatformServiceAccountNamespace, cfg.PlatformServiceAccountResyncInterval)
			}
		}
	})
	cases := []struct {
		name, namespace, bind, interval string
		wantNames                       []string
	}{
		{"namespace not a label", "Hypershell_PSA", "0.0.0.0:9443", "", []string{"HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE"}},
		{"namespace too long", strings.Repeat("a", 64), "0.0.0.0:9443", "", []string{"HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE"}},
		{"namespace without provisioner", "hypershell-psa", "", "", []string{"HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE", "HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS"}},
		{"interval not a duration", "", "", "ten minutes", []string{"HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL"}},
		{"interval too short", "", "", "59s", []string{"HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL"}},
		{"interval too long", "", "", "61m", []string{"HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS", tc.bind)
			t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE", tc.namespace)
			t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL", tc.interval)
			_, err := Load()
			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			for _, name := range tc.wantNames {
				if !strings.Contains(err.Error(), name) {
					t.Fatalf("error %q does not name %s", err, name)
				}
			}
		})
	}
}

// The API server user of the namespace self-check defaults to the base
// manifests' ServiceAccount in the control plane's namespace; a present but
// invalid value fails startup and names the setting (#1294 Decisions 24, 25).
// Verifies: PLAT-PSA-29.18
func TestLoadPlatformServiceAccountAPIServerUser(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_NAMESPACE", "hypershell-system")
		t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER", "")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if want := "system:serviceaccount:hypershell-system:hypershell-api-server"; cfg.PlatformServiceAccountAPIServerUser != want {
			t.Fatalf("user = %q, want %q", cfg.PlatformServiceAccountAPIServerUser, want)
		}
	})
	t.Run("set", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER", "system:serviceaccount:hyp0:api-server")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.PlatformServiceAccountAPIServerUser != "system:serviceaccount:hyp0:api-server" {
			t.Fatalf("user = %q", cfg.PlatformServiceAccountAPIServerUser)
		}
	})
	for _, value := range []string{"hypershell-api-server", "system:serviceaccount:hyp0", "system:serviceaccount:Hyp_0:api", "system:serviceaccount:hyp0:API_SERVER", "user:serviceaccount:hyp0:api"} {
		t.Run("invalid "+value, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER", value)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER") {
				t.Fatalf("Load error = %v, want one naming the setting", err)
			}
		})
	}
}

// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS defaults to
// 175 when unset or empty, accepts each limit, and fails startup naming the
// setting for a value outside 1 to 180 or with a unit.
// Verifies: PLAT-PSA-29.28, PLAT-PSA-29.30
func TestLoadPlatformServiceAccountAccessTokenLifespan(t *testing.T) {
	const setting = "HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS"
	t.Run("unset", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv(setting, "")
		if err := os.Unsetenv(setting); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.PlatformServiceAccountAccessTokenLifespanSeconds != 175 {
			t.Fatalf("lifespan = %d, want 175", cfg.PlatformServiceAccountAccessTokenLifespanSeconds)
		}
	})
	for value, want := range map[string]int{"": 175, "  ": 175, "1": 1, "180": 180, "170": 170, " 175 ": 175} {
		t.Run("accepted "+strconv.Quote(value), func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(setting, value)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.PlatformServiceAccountAccessTokenLifespanSeconds != want {
				t.Fatalf("lifespan = %d, want %d", cfg.PlatformServiceAccountAccessTokenLifespanSeconds, want)
			}
		})
	}
	for _, value := range []string{"0", "-5", "181", "175s", "3m", "abc", "+5", "1.5", "0x10", "99999999999999999999"} {
		t.Run("invalid "+value, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(setting, value)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), setting) {
				t.Fatalf("Load error = %v, want one naming %s", err, setting)
			}
		})
	}
}
