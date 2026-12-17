package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseEnableSandboxUpdates checks that empty means HyperShell's default
// (true) and that only booleans are accepted.
// Verifies: OSG-CORE-23.02, OSG-CORE-23.03
func TestParseEnableSandboxUpdates(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    bool
		wantErr bool
	}{
		{raw: "", want: true},
		{raw: "  ", want: true},
		{raw: "true", want: true},
		{raw: " TRUE ", want: true},
		{raw: "1", want: true},
		{raw: "false", want: false},
		{raw: "0", want: false},
		{raw: "yes", wantErr: true},
		{raw: "on", wantErr: true},
		{raw: "flase", wantErr: true},
	} {
		got, err := ParseEnableSandboxUpdates(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("Parse(%q) = %v, want error", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("Parse(%q) = %v, %v; want %v, nil", tc.raw, got, err, tc.want)
		}
	}
}

// TestBuild_EnableSandboxUpdates checks that the switch is rendered next to the
// other [openshell.gateway] keys in every workspace mode, false included, and
// that nil leaves it out.
// Verifies: OSG-CORE-23.01, OSG-CORE-23.04
func TestBuild_EnableSandboxUpdates(t *testing.T) {
	on, off := true, false
	for _, mode := range []string{"managed", "shared"} {
		for _, tc := range []struct {
			name string
			v    *bool
		}{{"true", &on}, {"false", &off}} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				b := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: mode}, Namespace: "openshell-deadbeefdeadbeef", EnableSandboxUpdates: tc.v, MutationAdmissionLimitPerCaller: 50000}
				values, err := b.Build()
				if err != nil {
					t.Fatal(err)
				}
				section := gatewayTOMLSection(t, values)
				if got := section["enable_sandbox_updates"]; got != *tc.v {
					t.Errorf("enable_sandbox_updates = %v (%T), want %v", got, got, *tc.v)
				}
				if got := section["mutation_admission_limit_per_caller"]; got != uint32(50000) {
					t.Errorf("other [openshell.gateway] keys must be kept: %v", section)
				}
			})
		}
	}
	t.Run("nil", func(t *testing.T) {
		b := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed"}, Namespace: "openshell-deadbeefdeadbeef"}
		values, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := gatewayTOMLSection(t, values)["enable_sandbox_updates"]; ok {
			t.Error("enable_sandbox_updates set without a configured value")
		}
	})
}

// TestBuild_EnableSandboxUpdatesRendersInChart renders the vendored chart and
// checks the switch lands in gateway.toml. Skipped without helm.
// Verifies: OSG-CORE-23.01
func TestBuild_EnableSandboxUpdatesRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	on := true
	b := ValuesBuilder{
		Gateway: GatewayConfig{
			Image:               "quay.io/test/gateway@" + digest,
			SupervisorImage:     "quay.io/test/supervisor@" + digest,
			SandboxRuntimeImage: "quay.io/test/runtime@" + digest,
			WorkspaceMode:       "managed",
			ServerDnsNames:      []string{"gateway.example.com"},
		},
		Namespace:            "openshell-deadbeefdeadbeef",
		HasCertManager:       true,
		EnableSandboxUpdates: &on,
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
	if !strings.Contains(string(out), "enable_sandbox_updates = true") {
		t.Errorf("rendered chart missing enable_sandbox_updates = true")
	}
}
