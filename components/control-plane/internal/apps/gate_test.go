package apps

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Verifies: OSG-SVCX-21.01, OSG-SVCX-21.02
func TestSettingsRendersNothingWhileAGateIsUnmet(t *testing.T) {
	write := func(cfg Config) string {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "apps.json")
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	partial := Config{Domain: "apps.example.test", ProxyImage: "proxy:1", GatewayName: "openshift-default"}
	if domain, _, err := Settings(write(partial), "openshell-0123456789abcdef"); err == nil || domain != "" {
		t.Fatalf("unapproved TLS enforcement rendered domain %q", domain)
	}
	full := partial
	full.TLSEnforcementApproval = "SUPPORTEX-1"
	domain, name, err := Settings(write(full), "openshell-0123456789abcdef")
	if err != nil || domain != "apps.example.test" || name != "openshell-0123456789abcdef" {
		t.Fatalf("configured ingress: %q %q %v", domain, name, err)
	}
}
