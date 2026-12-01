package helm

import "testing"

// Verifies: OSG-CORE-21.01, OSG-OPWS-03.02
func TestRenderedSettingsTrackEveryRenderedInput(t *testing.T) {
	operator := &OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway", AllowedPodLabels: []string{"openclaw.dev/*"}}
	base := func() *RenderedSettings {
		return RenderedSettingsFor("operator", []string{"app.kubernetes.io/name"}, operator, "hypershell.io/gateway", "openshell-sandbox")
	}
	if got, want := base().Hash(), base().Hash(); got != want {
		t.Fatalf("identical settings must hash identically, got %q want %q", got, want)
	}
	for name, mutate := range map[string]func(*RenderedSettings){
		"deployment-wide Pod labels": func(s *RenderedSettings) {
			s.AllowedPodLabels = append(s.AllowedPodLabels, "app.kubernetes.io/managed-by")
		},
		"operator Pod labels": func(s *RenderedSettings) {
			s.Operator.Workspace.AllowedPodLabels = []string{"openclaw.dev/*", "app.kubernetes.io/managed-by"}
		},
		"sandbox runtime class": func(s *RenderedSettings) { s.Operator.SandboxRuntimeClass = "kata" },
	} {
		changed := base()
		mutate(changed)
		if changed.Hash() == base().Hash() {
			t.Errorf("a change to the %s must change the settings hash", name)
		}
	}

	// A managed gateway renders neither the operator trust configuration nor its
	// RuntimeClass, so those changes are not drift for it (OSG-OPWS-03.01).
	managed := RenderedSettingsFor("managed", []string{"openclaw.dev/*"}, operator, "hypershell.io/gateway", "openshell-sandbox")
	otherOperator := &OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway", AllowedPodLabels: []string{"example.org/*"}, MTLSAuth: true}
	if got := RenderedSettingsFor("managed", []string{"openclaw.dev/*"}, otherOperator, "hypershell.io/gateway", "kata").Hash(); got != managed.Hash() {
		t.Fatal("operator settings must not change a managed gateway's settings hash")
	}
	if managed.Operator != nil {
		t.Fatal("a managed gateway renders no operator settings")
	}
	// The deployment-wide allowlist is what a managed gateway does render.
	if RenderedSettingsFor("managed", []string{"openclaw.dev/*", "app"}, nil, "", "").Hash() == managed.Hash() {
		t.Fatal("the deployment-wide allowlist is drift for a managed gateway")
	}
}

// Verifies: OSG-CORE-21.01, OSG-OPWS-08.02
func TestRenderedSettingsCarryTheEffectiveAllowlist(t *testing.T) {
	operator := &OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway", AllowedPodLabels: []string{"openclaw.dev/*"}}
	if got := RenderedSettingsFor("operator", []string{"app.kubernetes.io/name"}, operator, "hypershell.io/gateway", "").AllowedPodLabels; len(got) != 2 {
		t.Fatalf("operator gateway effective allowlist = %v, want the union of both administrator settings", got)
	}
	if got := RenderedSettingsFor("managed", []string{"app.kubernetes.io/name"}, operator, "", "").AllowedPodLabels; len(got) != 1 || got[0] != "app.kubernetes.io/name" {
		t.Fatalf("managed gateway effective allowlist = %v, want only the deployment-wide setting", got)
	}
}

// Verifies: OSG-CORE-21.01
func TestRenderedSettingsIsZeroWhenNothingIsConfigured(t *testing.T) {
	// The default deployment: no allowlist, no operator configuration. Nothing
	// deployment-owned is rendered, so no gateway has to re-render to record it.
	if !RenderedSettingsFor("managed", nil, nil, "", "").IsZero() {
		t.Fatal("an unconfigured deployment renders no deployment-owned settings")
	}
	// The operator trust configuration is set, so an operator gateway does render
	// something even with the allowlist unset.
	if RenderedSettingsFor("operator", nil, &OperatorWorkspaceConfig{AllowedPodLabels: []string{"app"}}, "", "").IsZero() {
		t.Fatal("a configured operator gateway renders operator settings")
	}
	if RenderedSettingsFor("managed", []string{"app"}, nil, "", "").IsZero() {
		t.Fatal("a configured allowlist is rendered for a managed gateway")
	}
}
