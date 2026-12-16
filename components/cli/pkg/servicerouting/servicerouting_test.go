package servicerouting

import (
	"strings"
	"testing"
)

// Verifies: OSG-SVXT-02
func TestImageReasonsRecoverWithANewGatewayNeverAnUpgrade(t *testing.T) {
	for _, reason := range []string{"image_equivalence_unverified", "image_digest_changed"} {
		recovery := Recovery(reason)
		if !strings.Contains(recovery, "Create a new compatible gateway with service exposure enabled") {
			t.Errorf("%s recovery = %q, want the unsupported guidance", reason, recovery)
		}
		lower := strings.ToLower(recovery)
		if strings.Contains(lower, "upgrade") || strings.Contains(lower, "legacy routing") {
			t.Errorf("%s recovery must not offer an upgrade or legacy routing: %q", reason, recovery)
		}
	}
}

// Verifies: OSG-SVXT-06
func TestSummaryNamesEveryRoutingRecord(t *testing.T) {
	legacy, disabled := RecordLegacy, RecordDisabled
	cases := []struct {
		gateway Gateway
		want    string
	}{
		{Gateway{WorkspaceMode: "managed", Routing: &legacy}, "Service routing: legacy"},
		{Gateway{WorkspaceMode: "managed", Routing: &disabled}, "Service routing: direct"},
		{Gateway{WorkspaceMode: "managed"}, "Service routing: not recorded"},
		{Gateway{WorkspaceMode: "operator"}, "Service routing: not applicable"},
		{Gateway{WorkspaceMode: "managed", Routing: &disabled, CutoverPhase: "switching", CutoverReason: "image_digest_changed"}, "Service routing cutover: switching (image_digest_changed. HyperShell cannot prove"},
	}
	for _, c := range cases {
		if got := Summary(c.gateway); !strings.Contains(got, c.want) {
			t.Errorf("Summary(%+v) = %q, want it to contain %q", c.gateway, got, c.want)
		}
	}
}

// Verifies: OSG-SVXT-06
func TestValidateFlagAcceptsOnlyDirect(t *testing.T) {
	if err := ValidateFlag(Direct); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"legacy", "Direct", "disabled", ""} {
		if ValidateFlag(v) == nil {
			t.Errorf("ValidateFlag(%q) accepted a value other than direct", v)
		}
	}
}

// Verifies: OSG-SVXT-02.08
func TestReviewWithoutRestartsOmitsTheRestartStatement(t *testing.T) {
	var b strings.Builder
	if err := WriteReview(&b, "gw1", Inventory{Cutover: &Review{Allowed: false, Reason: "application_ingress_not_configured", Version: "v", AffectedServices: 0}}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "need a restart") {
		t.Errorf("no sandbox needs a restart, but the review says so:\n%s", out)
	}
	if !strings.Contains(out, "Cutover not available: application_ingress_not_configured. Application ingress is not configured") {
		t.Errorf("review must show the reason and recovery step:\n%s", out)
	}
}

// Verifies: OSG-SVXT-02.09, OSG-SVXT-06
func TestReviewNamesTheReasonOfAStalledCutover(t *testing.T) {
	var b strings.Builder
	if err := WriteReview(&b, "gw1", Inventory{Cutover: &Review{Reason: "cutover_in_progress", Version: "v", Phase: "switching", CutoverReason: "image_digest_changed"}}); err != nil {
		t.Fatal(err)
	}
	if out := b.String(); !strings.Contains(out, "Cutover phase: switching (image_digest_changed. ") {
		t.Errorf("a stalled cutover must name its reason and recovery step:\n%s", out)
	}
}

// A review cut at 100 names states the full number and how many are not
// listed (STD-API-01).
// Verifies: OSG-SVXT-02.08
func TestReviewStatesTheTotalOfACutRestartList(t *testing.T) {
	var b strings.Builder
	review := &Review{Allowed: true, Version: "v", RestartRequired: []string{"a", "b"}, RestartRequiredTotal: 120}
	if err := WriteReview(&b, "gw1", Inventory{Cutover: review}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"Sandboxes that need a restart (120): a, b", "118 more not listed."} {
		if !strings.Contains(out, want) {
			t.Errorf("review must contain %q:\n%s", want, out)
		}
	}
}
