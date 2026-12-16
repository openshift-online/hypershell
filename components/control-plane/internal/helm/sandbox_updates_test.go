package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuild_EnableSandboxUpdates checks that the per-gateway in-place
// sandbox-update opt-in lands under gatewayConfig."openshell.gateway" only when
// the Gateway opted in: nil and false both omit the key so a gateway that never
// set the field keeps a byte-identical rendered gateway.toml and does not roll.
// Verifies: OSG-CORE-23.01, OSG-CORE-23.02
func TestBuild_EnableSandboxUpdates(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }

	b := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed", EnableSandboxUpdates: boolPtr(true)}, Namespace: "openshell-deadbeefdeadbeef"}
	values, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := gatewayTOMLSection(t, values)["enable_sandbox_updates"]; got != true {
		t.Errorf("enable_sandbox_updates = %v (%T), want true", got, got)
	}

	for name, field := range map[string]*bool{
		"nil":   nil,
		"false": boolPtr(false),
	} {
		b.Gateway.EnableSandboxUpdates = field
		values, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := gatewayTOMLSection(t, values)["enable_sandbox_updates"]; ok {
			t.Errorf("enable_sandbox_updates set with %s field: %v", name, values["gatewayConfig"])
		}
	}
}

// TestBuild_EnableSandboxUpdatesRendersInChart guards the value path end-to-end:
// renders the vendored chart with the opt-in set and asserts the key reaches the
// rendered gateway.toml, which is what gates
// openshell.v1.SandboxUpdates/UpdateSandbox in the gateway process. Skipped
// without helm.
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
	b := ValuesBuilder{
		Gateway: GatewayConfig{
			Image:                "quay.io/test/gateway@" + digest,
			SupervisorImage:      "quay.io/test/supervisor@" + digest,
			SandboxRuntimeImage:  "quay.io/test/runtime@" + digest,
			WorkspaceMode:        "managed",
			ServerDnsNames:       []string{"gateway.example.com"},
			EnableSandboxUpdates: func() *bool { t := true; return &t }(),
		},
		Namespace:      "openshell-deadbeefdeadbeef",
		HasCertManager: true,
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
