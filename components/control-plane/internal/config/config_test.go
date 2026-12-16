package config

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
)

// setRequiredEnv sets the configuration every control plane must have to start:
// a managed-cluster name and OIDC client credentials (Mandatory Cluster Identity).
func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HYPERSHELL_GRPC_SERVER_ADDR", "localhost:9000")
	t.Setenv("HYPERSHELL_MANAGED_CLUSTER_NAME", "local-kind")
	t.Setenv("HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES", "provider/kind,network/public,environment/kind")
	t.Setenv("OIDC_ISSUER", "http://keycloak.example/realms/hypershell")
	t.Setenv("OIDC_CLIENT_ID", "hypershell-control-plane")
	t.Setenv("OIDC_CLIENT_SECRET", "secret")
	t.Setenv("HYPERSHELL_CLUSTER_PLATFORM", ClusterPlatformKubernetes)
}

// TestLoadClusterPlatform covers the explicit host-platform contract
// (CTRL-CORE-16): accepted values load, an invalid value and an omitted setting
// both fail startup with an error naming the setting and its accepted values.
// Verifies: CTRL-CORE-16.01, CTRL-CORE-16.02, CTRL-CORE-16.03, CTRL-CORE-16.04
func TestLoadClusterPlatform(t *testing.T) {
	t.Run("accepted values load", func(t *testing.T) {
		for _, platform := range []string{ClusterPlatformOpenShift, ClusterPlatformKubernetes} {
			setRequiredEnv(t)
			t.Setenv("HYPERSHELL_CLUSTER_PLATFORM", platform)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() with platform %q: %v", platform, err)
			}
			if cfg.ClusterPlatform != platform {
				t.Fatalf("ClusterPlatform = %q, want %q", cfg.ClusterPlatform, platform)
			}
		}
	})

	t.Run("case and whitespace are normalized", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_CLUSTER_PLATFORM", "  OpenShift  ")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load(): %v", err)
		}
		if cfg.ClusterPlatform != ClusterPlatformOpenShift {
			t.Fatalf("ClusterPlatform = %q, want %q", cfg.ClusterPlatform, ClusterPlatformOpenShift)
		}
	})

	t.Run("invalid value fails naming accepted values", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_CLUSTER_PLATFORM", "openstack")
		_, err := Load()
		if err == nil {
			t.Fatal("Load() with invalid platform: want error, got nil")
		}
		for _, want := range []string{"HYPERSHELL_CLUSTER_PLATFORM", ClusterPlatformOpenShift, ClusterPlatformKubernetes} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("Load() error %q does not contain %q", err, want)
			}
		}
	})

	t.Run("omitted setting fails naming the setting", func(t *testing.T) {
		for _, mode := range []string{"unset", "blank"} {
			setRequiredEnv(t)
			if mode == "unset" {
				if err := os.Unsetenv("HYPERSHELL_CLUSTER_PLATFORM"); err != nil {
					t.Fatalf("unset: %v", err)
				}
			} else {
				t.Setenv("HYPERSHELL_CLUSTER_PLATFORM", "   ")
			}
			_, err := Load()
			if err == nil {
				t.Fatalf("Load() with %s platform: want error, got nil", mode)
			}
			if !strings.Contains(err.Error(), "HYPERSHELL_CLUSTER_PLATFORM") {
				t.Fatalf("Load() error %q does not name HYPERSHELL_CLUSTER_PLATFORM", err)
			}
		}
	})
}

// TestLoadRequiresClusterIdentity covers "Missing cluster name refuses to start"
// and "Missing OIDC credentials refuse to start": each required variable, when
// unset or blank, fails Load with an error naming that variable.
// Verifies: CTRL-CORE-01.02, CTRL-CORE-01.03
func TestLoadRequiresClusterIdentity(t *testing.T) {
	for _, name := range []string{
		"HYPERSHELL_MANAGED_CLUSTER_NAME",
		"HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES",
		"OIDC_ISSUER",
		"OIDC_CLIENT_ID",
		"OIDC_CLIENT_SECRET",
	} {
		for _, mode := range []string{"unset", "blank"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				setRequiredEnv(t)
				if mode == "unset" {
					if err := os.Unsetenv(name); err != nil {
						t.Fatalf("unset %s: %v", name, err)
					}
				} else {
					t.Setenv(name, "   ")
				}
				cfg, err := Load()
				if err == nil {
					t.Fatalf("Load() with %s %s: want error, got config %+v", name, mode, cfg)
				}
				if !strings.Contains(err.Error(), name) {
					t.Fatalf("Load() error %q does not name %s", err, name)
				}
			})
		}
	}
}

func TestLoadManagedClusterCapabilities(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES", " provider/aws, network/vpn,provider/aws, region/us-east-1, ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	want := []string{"provider/aws", "network/vpn", "region/us-east-1"}
	if got := strings.Join(cfg.ManagedClusterCapabilities, ","); got != strings.Join(want, ",") {
		t.Fatalf("ManagedClusterCapabilities = %v, want %v", cfg.ManagedClusterCapabilities, want)
	}
}

// TestLoadGatewayReconcileWorkers covers the GATEWAY_RECONCILE_WORKERS contract:
// unset uses the bounded default; a valid positive integer is honored; and an
// invalid or non-positive value warns and falls back to the default rather than
// disabling the pool. The resolved count is always >= 1.
// Verifies: GTW-CONC-01.01, GTW-CONC-01.02, GTW-CONC-03.01, GTW-CONC-03.02
func TestLoadGatewayReconcileWorkers(t *testing.T) {
	setRequiredEnv(t)

	cases := []struct {
		name     string
		envValue string
		envUnset bool
		want     int
	}{
		{name: "unset uses default", envUnset: true, want: DefaultGatewayReconcileWorkers},
		{name: "empty uses default", envValue: "", want: DefaultGatewayReconcileWorkers},
		{name: "valid value honored", envValue: "8", want: 8},
		{name: "one is honored", envValue: "1", want: 1},
		{name: "non-numeric falls back", envValue: "abc", want: DefaultGatewayReconcileWorkers},
		{name: "zero falls back", envValue: "0", want: DefaultGatewayReconcileWorkers},
		{name: "negative falls back", envValue: "-3", want: DefaultGatewayReconcileWorkers},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.envUnset {
				if err := os.Unsetenv("GATEWAY_RECONCILE_WORKERS"); err != nil {
					t.Fatalf("unset GATEWAY_RECONCILE_WORKERS: %v", err)
				}
			} else {
				t.Setenv("GATEWAY_RECONCILE_WORKERS", tc.envValue)
			}

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() with GATEWAY_RECONCILE_WORKERS=%q: unexpected error: %v", tc.envValue, err)
			}
			if cfg.GatewayReconcileWorkers != tc.want {
				t.Fatalf("Load() with GATEWAY_RECONCILE_WORKERS=%q: GatewayReconcileWorkers = %d, want %d", tc.envValue, cfg.GatewayReconcileWorkers, tc.want)
			}
			if cfg.GatewayReconcileWorkers < 1 {
				t.Fatalf("GatewayReconcileWorkers = %d, want >= 1", cfg.GatewayReconcileWorkers)
			}
		})
	}
}

func TestGetEnvInt(t *testing.T) {
	const key = "TEST_GET_ENV_INT"
	tests := []struct {
		name     string
		set      bool
		value    string
		fallback int
		min      int
		want     int
	}{
		{name: "unset uses fallback", set: false, fallback: 4, min: 1, want: 4},
		{name: "empty uses fallback", set: true, value: "", fallback: 4, min: 1, want: 4},
		{name: "valid parses", set: true, value: "12", fallback: 4, min: 1, want: 12},
		{name: "at minimum honored", set: true, value: "1", fallback: 4, min: 1, want: 1},
		{name: "below minimum falls back", set: true, value: "0", fallback: 4, min: 1, want: 4},
		{name: "negative falls back", set: true, value: "-5", fallback: 4, min: 1, want: 4},
		{name: "non-numeric falls back", set: true, value: "x", fallback: 4, min: 1, want: 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set {
				t.Setenv(key, tt.value)
			} else if err := os.Unsetenv(key); err != nil {
				t.Fatalf("unset %s: %v", key, err)
			}
			if got := getEnvInt(key, tt.fallback, tt.min); got != tt.want {
				t.Fatalf("getEnvInt(%q, %d, %d) = %d, want %d", tt.value, tt.fallback, tt.min, got, tt.want)
			}
		})
	}
}

// TestLoadGatewayResources checks GATEWAY_RESOURCES handling: unset leaves the
// override nil (chart values use the defaults), a valid value is parsed, and an
// invalid value fails startup instead of silently falling back.
func TestLoadGatewayResources(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		setRequiredEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.GatewayResources != nil {
			t.Errorf("GatewayResources = %v, want nil", cfg.GatewayResources)
		}
	})

	t.Run("valid", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_RESOURCES", `{"requests":{"memory":"1Gi"},"limits":{"memory":"2Gi"}}`)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.GatewayResources == nil {
			t.Fatal("GatewayResources = nil, want parsed value")
		}
		if got := cfg.GatewayResources.Limits.Memory().String(); got != "2Gi" {
			t.Errorf("limits.memory = %s, want 2Gi", got)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_RESOURCES", `{"limits":{"cpu":"1"}}`)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GATEWAY_RESOURCES") {
			t.Fatalf("Load() error = %v, want GATEWAY_RESOURCES error", err)
		}
	})
}

// TestLoadMutationAdmissionLimit checks GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER:
// unset gives HyperShell's default of 50000, a valid value is parsed, and an
// invalid one fails startup instead of being dropped.
// Verifies: OSG-CORE-21.02, OSG-CORE-21.03
func TestLoadMutationAdmissionLimit(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		setRequiredEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.MutationAdmissionLimitPerCaller != 50000 {
			t.Errorf("MutationAdmissionLimitPerCaller = %d, want 50000", cfg.MutationAdmissionLimitPerCaller)
		}
	})

	t.Run("valid", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER", "10000")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.MutationAdmissionLimitPerCaller != 10000 {
			t.Errorf("MutationAdmissionLimitPerCaller = %d, want 10000", cfg.MutationAdmissionLimitPerCaller)
		}
	})

	for _, raw := range []string{"0", "2000000", "lots"} {
		t.Run("invalid "+raw, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER", raw)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER") {
				t.Fatalf("Load() error = %v, want GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER error", err)
			}
		})
	}
}

// TestLoadOperatorWorkspaceSettings covers the administrator-owned operator
// settings (OSG-OPWS-02/03): both default to empty and are read from their env
// vars. They are control-plane configuration, never caller input.
func TestLoadOperatorWorkspaceSettings(t *testing.T) {
	t.Run("default empty", func(t *testing.T) {
		setRequiredEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.OperatorNamespaceLabelKey != "" {
			t.Errorf("OperatorNamespaceLabelKey = %q, want empty", cfg.OperatorNamespaceLabelKey)
		}
		if cfg.OperatorSandboxRuntimeClass != "" {
			t.Errorf("OperatorSandboxRuntimeClass = %q, want empty", cfg.OperatorSandboxRuntimeClass)
		}
	})

	t.Run("set from env", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY", "oce.example.com/tenant")
		t.Setenv("GATEWAY_OPERATOR_SANDBOX_RUNTIME_CLASS", "kata")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.OperatorNamespaceLabelKey != "oce.example.com/tenant" {
			t.Errorf("OperatorNamespaceLabelKey = %q, want %q", cfg.OperatorNamespaceLabelKey, "oce.example.com/tenant")
		}
		if cfg.OperatorSandboxRuntimeClass != "kata" {
			t.Errorf("OperatorSandboxRuntimeClass = %q, want %q", cfg.OperatorSandboxRuntimeClass, "kata")
		}
	})
}

// TestLoadCITokenExchangeMode covers PLAT-CITR-08: the token-exchange authorization
// mode is config-driven. It defaults to fgap-v1 (the live fleet mode), accepts the
// two valid modes, and rejects an unknown value rather than silently falling back.
func TestLoadCITokenExchangeMode(t *testing.T) {
	t.Run("defaults to fgap-v1", func(t *testing.T) {
		setRequiredEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.CITokenExchangeMode != CITokenExchangeModeFGAPv1 {
			t.Errorf("CITokenExchangeMode = %q, want the default %q", cfg.CITokenExchangeMode, CITokenExchangeModeFGAPv1)
		}
	})

	for _, mode := range []string{CITokenExchangeModeFGAPv1, CITokenExchangeModeV2Attribute} {
		t.Run("accepts "+mode, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("HYPERSHELL_CI_TOKEN_EXCHANGE_MODE", mode)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if cfg.CITokenExchangeMode != mode {
				t.Errorf("CITokenExchangeMode = %q, want %q", cfg.CITokenExchangeMode, mode)
			}
		})
	}

	t.Run("rejects unknown", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_CI_TOKEN_EXCHANGE_MODE", "v3-magic")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HYPERSHELL_CI_TOKEN_EXCHANGE_MODE") {
			t.Fatalf("Load() error = %v, want HYPERSHELL_CI_TOKEN_EXCHANGE_MODE error", err)
		}
	})
}

// TestLoadPublicAPIURL covers PLAT-CITR-06: the optional public API URL names the
// CI token broker in CITrust status. It is empty by default, loses a trailing
// slash, and a value that is not an http or https URL fails startup with the
// setting's name.
// Verifies: PLAT-CITR-06.04
func TestLoadPublicAPIURL(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv(PublicAPIURLSetting, "")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.PublicAPIURL != "" {
			t.Errorf("PublicAPIURL = %q, want empty", cfg.PublicAPIURL)
		}
	})
	t.Run("trims a trailing slash", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv(PublicAPIURLSetting, " https://api.example.com/ ")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.PublicAPIURL != "https://api.example.com" {
			t.Errorf("PublicAPIURL = %q, want https://api.example.com", cfg.PublicAPIURL)
		}
	})
	for _, bad := range []string{"api.example.com", "file" + ":///etc/passwd", "https://", "https://api.example.com?x=1", "https://api.example.com#f"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(PublicAPIURLSetting, bad)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), PublicAPIURLSetting) {
				t.Fatalf("Load() error = %v, want a %s error", err, PublicAPIURLSetting)
			}
		})
	}
}

// Verifies: OSG-CORE-21.01, OSG-CORE-21.03
func TestLoadAllowedPodLabels(t *testing.T) {
	t.Run("unset allows nothing", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_ALLOWED_POD_LABELS", "")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if len(cfg.AllowedPodLabels) != 0 {
			t.Fatalf("AllowedPodLabels = %v, want none", cfg.AllowedPodLabels)
		}
	})

	t.Run("parses a comma-separated list", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_ALLOWED_POD_LABELS", "openclaw.dev/*, app.kubernetes.io/name,app.kubernetes.io/name")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		want := []string{"openclaw.dev/*", "app.kubernetes.io/name"}
		if !slices.Equal(cfg.AllowedPodLabels, want) {
			t.Fatalf("AllowedPodLabels = %v, want %v", cfg.AllowedPodLabels, want)
		}
	})

	t.Run("an invalid pattern fails startup", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GATEWAY_ALLOWED_POD_LABELS", "openclaw.dev/*,*")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GATEWAY_ALLOWED_POD_LABELS") {
			t.Fatalf("Load() error = %v, want GATEWAY_ALLOWED_POD_LABELS error", err)
		}
	})
}

// TestLoadWorkspaceStorageClass covers the sandbox workspace StorageClass
// setting (OSG-CORE-22): unset or blank keeps the cluster default, a valid
// StorageClass name loads, and a value that is not a DNS-1123 subdomain fails
// startup with an error naming the setting instead of falling back.
// Verifies: OSG-CORE-22.03
func TestLoadWorkspaceStorageClass(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "unset keeps the cluster default", value: "", want: ""},
		{name: "blank keeps the cluster default", value: "   ", want: ""},
		{name: "a StorageClass name loads", value: "ibmc-vpc-block-metro-10iops-tier", want: "ibmc-vpc-block-metro-10iops-tier"},
		{name: "a dotted subdomain loads", value: "fast.storage.example.com", want: "fast.storage.example.com"},
		{name: "surrounding whitespace is trimmed", value: " wffc-class ", want: "wffc-class"},
		{name: "uppercase and underscore fail startup", value: "Fast_SSD", wantErr: true},
		{name: "a leading hyphen fails startup", value: "-fast", wantErr: true},
		{name: "a slash fails startup", value: "storage/fast", wantErr: true},
		{name: "an over-long name fails startup", value: strings.Repeat("a", 254), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("GATEWAY_WORKSPACE_STORAGE_CLASS", tc.value)
			cfg, err := Load()
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "GATEWAY_WORKSPACE_STORAGE_CLASS") {
					t.Fatalf("Load() error = %v, want an error naming GATEWAY_WORKSPACE_STORAGE_CLASS", err)
				}
				if cfg != nil {
					t.Fatalf("Load() returned a config with an invalid class; want no fallback")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if cfg.WorkspaceStorageClass != tc.want {
				t.Fatalf("WorkspaceStorageClass = %q, want %q", cfg.WorkspaceStorageClass, tc.want)
			}
		})
	}
}

// Verifies: OSG-OPWS-08.02, OSG-OPWS-08.04
func TestLoadOperatorWorkspaceTrust(t *testing.T) {
	for _, tc := range []struct {
		name      string
		raw       string
		label     string
		wantError bool
	}{
		{name: "invalid JSON", raw: `{`, wantError: true},
		{name: "invalid label", raw: `{"namespaceLabelKey":"*","allowedPodLabels":["openclaw.dev/*"]}`, wantError: true},
		{name: "JSON supplies label"},
		{name: "matching labels", label: "hypershell.io/gateway"},
		{name: "conflicting labels", label: "other.example/gateway", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredEnv(t)
			raw := tc.raw
			if raw == "" {
				raw = `{"namespaceLabelKey":"hypershell.io/gateway","allowedPodLabels":["openclaw.dev/*"]}`
			}
			t.Setenv("GATEWAY_OPERATOR_WORKSPACE", raw)
			t.Setenv("GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY", tc.label)
			cfg, err := Load()
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "GATEWAY_OPERATOR_WORKSPACE") {
					t.Fatalf("Load() error = %v, want operator workspace configuration error", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.OperatorWorkspace == nil || cfg.OperatorNamespaceLabelKey != cfg.OperatorWorkspace.NamespaceLabelKey {
				t.Fatal("namespace discovery and deletion must use the validated workspace label")
			}
		})
	}
}

// TestLoadSelfCheckInterval covers PLAT-HLTH-04: the self-check cadence is
// deployment configuration with a documented default, and a zero, unset, or
// invalid value falls back to that default.
func TestLoadSelfCheckInterval(t *testing.T) {
	cases := []struct {
		name  string
		value string
		set   bool
		want  string
	}{
		{name: "unset falls back to default", set: false, want: DefaultSelfCheckInterval.String()},
		{name: "explicit value is adopted", set: true, value: "30s", want: "30s"},
		{name: "zero falls back to default", set: true, value: "0s", want: DefaultSelfCheckInterval.String()},
		{name: "invalid falls back to default", set: true, value: "nonsense", want: DefaultSelfCheckInterval.String()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredEnv(t)
			if tc.set {
				t.Setenv("HYPERSHELL_SELF_CHECK_INTERVAL", tc.value)
			} else {
				_ = os.Unsetenv("HYPERSHELL_SELF_CHECK_INTERVAL")
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if cfg.SelfCheckInterval.String() != tc.want {
				t.Fatalf("SelfCheckInterval = %s, want %s", cfg.SelfCheckInterval, tc.want)
			}
		})
	}
}

// TestLoadDiscoveryEnabled covers OSG-DISC-06: service discovery is off unless
// deployment configuration turns it on, so an unset variable leaves every
// existing gateway path unchanged.
// Verifies: OSG-DISC-06.01, OSG-DISC-06.02
func TestLoadDiscoveryEnabled(t *testing.T) {
	t.Run("unset is off", func(t *testing.T) {
		setRequiredEnv(t)
		_ = os.Unsetenv("HYPERSHELL_DISCOVERY_ENABLED")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.DiscoveryEnabled {
			t.Fatal("DiscoveryEnabled = true, want false when HYPERSHELL_DISCOVERY_ENABLED is unset")
		}
	})

	t.Run("enabled by configuration", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("HYPERSHELL_DISCOVERY_ENABLED", "true")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if !cfg.DiscoveryEnabled {
			t.Fatal("DiscoveryEnabled = false, want true when HYPERSHELL_DISCOVERY_ENABLED=true")
		}
	})
}

// TestForgeSettings covers the optional forge settings (CTRL-CORE-06, "Forge
// settings"): with neither set the control plane starts and logs one line for
// each; an empty value counts as unset; a base that is not an absolute https or
// http URL fails startup with an error that names the setting.
// Verifies: CTRL-CORE-06.23
func TestForgeSettings(t *testing.T) {
	captureLog := func(t *testing.T, fn func()) string {
		t.Helper()
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
		defer slog.SetDefault(prev)
		fn()
		return buf.String()
	}
	t.Run("unset settings start and log one line each", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv(GitHubAPIBaseSetting, "")
		t.Setenv(GitHubTokenFileSetting, "")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() with no forge settings: %v", err)
		}
		out := captureLog(t, func() { cfg.LogUnsetForgeSettings(context.Background()) })
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], GitHubAPIBaseSetting) ||
			!strings.Contains(lines[0], DefaultGitHubAPIBase) || !strings.Contains(lines[1], GitHubTokenFileSetting) {
			t.Fatalf("log = %q, want one line for each unset setting", out)
		}
	})
	t.Run("set settings log nothing", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv(GitHubAPIBaseSetting, "https://ghe.example.com/api/v3")
		t.Setenv(GitHubTokenFileSetting, "/var/run/secrets/github/token")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load(): %v", err)
		}
		if out := captureLog(t, func() { cfg.LogUnsetForgeSettings(context.Background()) }); out != "" {
			t.Fatalf("log = %q, want nothing for set settings", out)
		}
	})
	t.Run("a base that is not an absolute URL fails startup", func(t *testing.T) {
		for _, bad := range []string{"api.github.com", "https://", "github.com/api/v3"} {
			setRequiredEnv(t)
			t.Setenv(GitHubAPIBaseSetting, bad)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), GitHubAPIBaseSetting) {
				t.Fatalf("Load() with %s=%q: err = %v, want an error naming the setting", GitHubAPIBaseSetting, bad, err)
			}
		}
	})
}
