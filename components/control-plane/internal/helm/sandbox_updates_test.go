package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuild_NoSandboxUpdatesSetting checks that no sandbox-update setting is
// rendered into [openshell.gateway] in any workspace mode, and that the other
// keys of that table are kept.
// Verifies: OSG-CORE-23.05
func TestBuild_NoSandboxUpdatesSetting(t *testing.T) {
	for _, mode := range []string{"managed", "shared"} {
		t.Run(mode, func(t *testing.T) {
			b := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: mode}, Namespace: "openshell-deadbeefdeadbeef", MutationAdmissionLimitPerCaller: 50000}
			values, err := b.Build()
			if err != nil {
				t.Fatal(err)
			}
			section := gatewayTOMLSection(t, values)
			if v, ok := section["enable_sandbox_updates"]; ok {
				t.Errorf("enable_sandbox_updates = %v; no sandbox-update setting may be rendered", v)
			}
			if got := section["mutation_admission_limit_per_caller"]; got != uint32(50000) {
				t.Errorf("other [openshell.gateway] keys must be kept: %v", section)
			}
		})
	}
}

// TestBuild_NoSandboxUpdatesSettingInChart renders the vendored chart and
// checks gateway.toml has no sandbox-update setting. Skipped without helm.
// Verifies: OSG-CORE-23.05
func TestBuild_NoSandboxUpdatesSettingInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	b := ValuesBuilder{
		Gateway: GatewayConfig{
			Image:               "quay.io/test/gateway@" + digest,
			SupervisorImage:     "quay.io/test/supervisor@" + digest,
			SandboxRuntimeImage: "quay.io/test/runtime@" + digest,
			WorkspaceMode:       "managed",
			ServerDnsNames:      []string{"gateway.example.com"},
		},
		Namespace:                       "openshell-deadbeefdeadbeef",
		HasCertManager:                  true,
		MutationAdmissionLimitPerCaller: 50000,
	}
	values, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	valuesFile := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
		"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "enable_sandbox_updates") {
		t.Errorf("rendered chart contains enable_sandbox_updates")
	}
	if !strings.Contains(string(out), "mutation_admission_limit_per_caller = 50000") {
		t.Errorf("rendered chart lost mutation_admission_limit_per_caller")
	}
}
