package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseMutationAdmissionLimitPerCaller checks the bounds OpenShell accepts
// (1 through 1000000) and that empty means HyperShell's default of 50000.
// Verifies: OSG-CORE-20.02, OSG-CORE-20.03
func TestParseMutationAdmissionLimitPerCaller(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    uint32
		wantErr bool
	}{
		{raw: "", want: 50000},
		{raw: "  ", want: 50000},
		{raw: "1", want: 1},
		{raw: " 10000 ", want: 10000},
		{raw: "1000000", want: 1000000},
		{raw: "0", wantErr: true},
		{raw: "1000001", wantErr: true},
		{raw: "-5", wantErr: true},
		{raw: "1e4", wantErr: true},
		{raw: "ten", wantErr: true},
		{raw: "99999999999", wantErr: true},
	} {
		got, err := ParseMutationAdmissionLimitPerCaller(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("Parse(%q) = %d, want error", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("Parse(%q) = %d, %v; want %d, nil", tc.raw, got, err, tc.want)
		}
	}
}

func gatewayTOMLSection(t *testing.T, values map[string]interface{}) map[string]interface{} {
	t.Helper()
	gc, _ := values["gatewayConfig"].(map[string]interface{})
	section, _ := gc["openshell.gateway"].(map[string]interface{})
	if section == nil {
		t.Fatalf("gatewayConfig.\"openshell.gateway\" missing from values: %v", values["gatewayConfig"])
	}
	return section
}

// TestBuild_MutationAdmissionLimit checks that a configured limit is set next
// to the other [openshell.gateway] keys, and that zero leaves it out.
// Verifies: OSG-CORE-20.01
func TestBuild_MutationAdmissionLimit(t *testing.T) {
	t.Run("set", func(t *testing.T) {
		b := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed"}, Namespace: "openshell-deadbeefdeadbeef", MutationAdmissionLimitPerCaller: 10000}
		values, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		section := gatewayTOMLSection(t, values)
		if got := section["mutation_admission_limit_per_caller"]; got != uint32(10000) {
			t.Errorf("mutation_admission_limit_per_caller = %v (%T), want 10000", got, got)
		}
		if section["enable_gateway_service_routing"] != false {
			t.Errorf("enable_gateway_service_routing must be false for managed gateways (OSG-ROUT-13.04): %v", section)
		}
	})
	t.Run("zero", func(t *testing.T) {
		b := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed"}, Namespace: "openshell-deadbeefdeadbeef"}
		values, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := gatewayTOMLSection(t, values)["mutation_admission_limit_per_caller"]; ok {
			t.Error("mutation_admission_limit_per_caller set without a configured limit")
		}
	})
}

// TestBuild_MutationAdmissionLimitRendersInChart renders the vendored chart and
// checks the limit lands in gateway.toml as an integer. Skipped without helm.
// Verifies: OSG-CORE-20.01
func TestBuild_MutationAdmissionLimitRendersInChart(t *testing.T) {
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
		MutationAdmissionLimitPerCaller: 10000,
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
	if !strings.Contains(string(out), "mutation_admission_limit_per_caller = 10000") {
		t.Errorf("rendered chart missing mutation_admission_limit_per_caller = 10000")
	}
}
