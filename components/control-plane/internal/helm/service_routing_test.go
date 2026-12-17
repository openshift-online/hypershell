package helm

import (
	"strings"
	"testing"
)

func managedValues() map[string]interface{} {
	values := map[string]interface{}{}
	setNestedValue(values, managedWorkspaceModeValue, "server", "drivers", workspaceModeValueParentKey, "workspaceMode")
	return values
}

// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.04
func TestValuesBuilderRendersTheManagedRoutingDecision(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		mode     string
		decision *bool
		want     bool
	}{
		// A new managed gateway renders routing off from its first pass.
		{managedWorkspaceModeValue, nil, false},
		{managedWorkspaceModeValue, &off, false},
		// A legacy gateway renders its routing on explicitly.
		{managedWorkspaceModeValue, &on, true},
		// Shared and operator gateways keep gateway-mediated routing.
		{"shared", nil, true},
		{"operator", &off, true},
	} {
		b := &ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: tc.mode, GatewayServiceRouting: tc.decision}}
		if got := b.gatewayServiceRouting(); got != tc.want {
			t.Errorf("mode %s decision %v: got %v, want %v", tc.mode, tc.decision, got, tc.want)
		}
	}
}

// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.03, OSG-SVXT-03
func TestShellClientRendersOnlyAnEstablishedRoutingDecision(t *testing.T) {
	c := &ShellClient{}
	c.RequireServiceRoutingDecisions()
	const ns = "openshell-0011223344556677"

	// No decision: managed values are refused rather than rendered from a
	// default, so an unknown deployed value can never be overwritten.
	if err := c.applyServiceRoutingDecision(ns, managedValues()); err == nil || !strings.Contains(err.Error(), "not established") {
		t.Fatalf("managed values without a decision: %v", err)
	}
	// Non-managed values keep the builder's value and need no decision.
	shared := map[string]interface{}{}
	setNestedValue(shared, true, GatewayServiceRoutingPath...)
	if err := c.applyServiceRoutingDecision(ns, shared); err != nil {
		t.Fatalf("shared values: %v", err)
	}
	if v, _ := LookupValue(shared, GatewayServiceRoutingPath...); v != true {
		t.Fatalf("shared routing changed to %v", v)
	}

	// The decision overrides whatever the builder rendered.
	for _, render := range []bool{true, false} {
		c.SetServiceRoutingDecision(ns, render)
		values := managedValues()
		setNestedValue(values, !render, GatewayServiceRoutingPath...)
		if err := c.applyServiceRoutingDecision(ns, values); err != nil {
			t.Fatalf("decision %v: %v", render, err)
		}
		if v, _ := LookupValue(values, GatewayServiceRoutingPath...); v != render {
			t.Fatalf("decision %v rendered %v", render, v)
		}
	}
	// A cleared decision must be decided again by the next pass.
	c.ClearServiceRoutingDecision(ns)
	if err := c.applyServiceRoutingDecision(ns, managedValues()); err == nil {
		t.Fatal("a cleared decision must not be reused")
	}
}
