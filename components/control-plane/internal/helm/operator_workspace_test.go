package helm

import (
	"strings"
	"testing"
)

// Verifies: OSG-OPWS-08.01, OSG-OPWS-08.02
func TestOperatorWorkspaceConfiguration(t *testing.T) {
	valid := `{"namespaceLabelKey":"example.org/workspace","allowedPodLabels":["example.org/*","app.kubernetes.io/name"]}`
	for _, raw := range []string{
		`{}`, `null`, valid + `{}`, strings.Replace(valid, "example.org/workspace", "*", 1),
		strings.Replace(valid, "example.org/*", "*", 1),
		strings.Replace(valid, "namespaceLabelKey", "namespaceLabels", 1),
		strings.Replace(valid, "{", `{"allowDriverConfig":"true",`, 1),
	} {
		if _, err := ParseOperatorWorkspace(raw); err == nil {
			t.Errorf("accepted invalid operator configuration %s", raw)
		}
	}
	config, err := ParseOperatorWorkspace(valid)
	if err != nil {
		t.Fatal(err)
	}
	optIn, err := ParseOperatorWorkspace(strings.Replace(valid, "{", `{"allowDriverConfig":true,"disableResourceAdmission":true,"mtlsAuth":true,`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if !optIn.AllowDriverConfig || !optIn.DisableResourceAdmission || !optIn.MTLSAuth {
		t.Fatal("explicit administrator permissions were not parsed")
	}
	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode: "operator",
			OIDC:          OIDCConfig{Issuer: "https://identity.example.org"},
			Route:         RouteConfig{},
		},
		Namespace:                 "openshell-deadbeefdeadbeef",
		OperatorWorkspace:         config,
		OperatorNamespaceLabelKey: config.NamespaceLabelKey,
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatal(err)
	}
	// Gateway API must retain bearer-only OIDC while direct operator RPCs can
	// authenticate with a client certificate, without losing the configured CA.
	server := values["server"].(map[string]interface{})
	if server["tls"].(map[string]interface{})["enableMtls"] != true {
		t.Fatal("operator client CA was disabled by Gateway API routing")
	}
	driver := server["drivers"].(map[string]interface{})["kubernetes"].(map[string]interface{})
	if driver["operatorNamespaceLabel"] != config.NamespaceLabelKey+"="+builder.Namespace || driver["allowDriverConfig"] != false {
		t.Fatal("trusted operator namespace or driver configuration was not propagated")
	}
	if driver["resourceAdmission"].(map[string]interface{})["enabled"] != true ||
		values["gatewayConfig"].(map[string]interface{})["openshell.gateway.mtls_auth"].(map[string]interface{})["enabled"] != false {
		t.Fatal("operator defaults must retain resource approval and disable client-certificate authentication")
	}
	builder.OperatorWorkspace = nil
	if _, err := builder.Build(); err == nil {
		t.Fatal("operator mode without an explicit trust configuration must fail closed")
	}
}

// Verifies: OSG-OPWS-03.02
func TestOperatorSettingsHashCoversEveryRenderedInput(t *testing.T) {
	base := func() *OperatorSettings {
		return OperatorSettingsFor(&OperatorWorkspaceConfig{
			NamespaceLabelKey: "hypershell.io/gateway",
			AllowedPodLabels:  []string{"openclaw.dev/*", "app.kubernetes.io/name"},
		}, "hypershell.io/gateway", "openshell-sandbox")
	}
	if got, want := base().Hash(), base().Hash(); got != want {
		t.Fatalf("identical settings must hash identically, got %q want %q", got, want)
	}
	for name, mutate := range map[string]func(*OperatorSettings){
		"added pod label": func(s *OperatorSettings) {
			s.Workspace.AllowedPodLabels = append(s.Workspace.AllowedPodLabels, "app.kubernetes.io/managed-by")
		},
		// The rendered gateway.toml keeps the configured order, so a reordering is
		// a rendered-config change and must not compare equal.
		"reordered pod labels": func(s *OperatorSettings) {
			s.Workspace.AllowedPodLabels[0], s.Workspace.AllowedPodLabels[1] = s.Workspace.AllowedPodLabels[1], s.Workspace.AllowedPodLabels[0]
		},
		"driver configuration":    func(s *OperatorSettings) { s.Workspace.AllowDriverConfig = true },
		"resource admission":      func(s *OperatorSettings) { s.Workspace.DisableResourceAdmission = true },
		"client-certificate auth": func(s *OperatorSettings) { s.Workspace.MTLSAuth = true },
		"namespace label key":     func(s *OperatorSettings) { s.NamespaceLabelKey = "example.org/workspace" },
		"sandbox runtime class":   func(s *OperatorSettings) { s.SandboxRuntimeClass = "kata" },
	} {
		changed := base()
		mutate(changed)
		if changed.Hash() == base().Hash() {
			t.Errorf("a change to the %s must change the settings hash", name)
		}
	}
	// namespaceLabelKey inside the JSON only validates the configuration; the
	// selector key above is what the chart renders, and startup requires the two
	// to match. Re-rendering for the unused copy would roll pods for nothing.
	validationOnly := base()
	validationOnly.Workspace.NamespaceLabelKey = "example.org/workspace"
	if validationOnly.Hash() != base().Hash() {
		t.Fatal("a validation-only field must not change the settings hash")
	}
}
