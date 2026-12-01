package e2e

import (
	"slices"
	"testing"
)

// fleetFixture is a hyp0-like fleet: a hub that does not opt in, two spokes that
// opt in to the matrix (one on the hub's own cluster, one Kata spoke), an
// experimental spoke that does not opt in, and an unregistered cluster.
func fleetFixture() []matrixCluster {
	return []matrixCluster{
		{ID: "id-hub", Name: "hub", OidcSubject: "sub-hub", Capabilities: []string{"purpose/hub"}},
		{ID: "id-spoke2", Name: "spoke2", OidcSubject: "sub-2", Capabilities: []string{"provider/ibm", "network/public", "runtime/kata", "purpose/release-matrix"}},
		{ID: "id-spoke1", Name: "spoke1", OidcSubject: "sub-1", Capabilities: []string{"provider/ibm", "network/public", "purpose/release-check", "purpose/release-matrix"}},
		{ID: "id-spoke3", Name: "spoke3", OidcSubject: "sub-3", Capabilities: []string{"provider/ibm", "environment/experimental"}},
		{ID: "id-unregistered", Name: "unregistered", Capabilities: []string{"provider/aws", "purpose/release-matrix"}},
	}
}

func targetNames(f matrixFleet) []string {
	out := make([]string, 0, len(f.targets))
	for _, target := range f.targets {
		out = append(out, target.Name)
	}
	return out
}

// Without a required label the matrix covers every registered cluster once,
// sorted by name; the unregistered cluster is skipped.
// Verifies: E2E-CORE-30.01, E2E-CORE-30.03
func TestBuildMatrixFleetWholeFleet(t *testing.T) {
	fleet := buildMatrixFleet(fleetFixture(), "")

	if got, want := targetNames(fleet), []string{"hub", "spoke1", "spoke2", "spoke3"}; !slices.Equal(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if fleet.registered != 4 {
		t.Fatalf("registered = %d, want 4", fleet.registered)
	}
}

// With a required label only the opted-in clusters are covered, one suite each,
// whatever labels they share.
// Verifies: E2E-CORE-30.03, E2E-CORE-30.05
func TestBuildMatrixFleetRequiredCapability(t *testing.T) {
	fleet := buildMatrixFleet(fleetFixture(), "purpose/release-matrix")

	if got, want := targetNames(fleet), []string{"spoke1", "spoke2"}; !slices.Equal(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if fleet.registered != 4 {
		t.Fatalf("registered = %d, want 4", fleet.registered)
	}
}

// Each suite pins its cluster by name and requires every label the cluster
// advertises, sorted, so the API also checks those labels resolve.
// Verifies: E2E-CORE-30.01
func TestMatrixTargetSelector(t *testing.T) {
	fleet := buildMatrixFleet(fleetFixture(), "purpose/release-matrix")

	want := map[string][]string{
		"spoke1": {"network/public", "provider/ibm", "purpose/release-check", "purpose/release-matrix", "managed-cluster/spoke1"},
		"spoke2": {"network/public", "provider/ibm", "purpose/release-matrix", "runtime/kata", "managed-cluster/spoke2"},
	}
	for _, target := range fleet.targets {
		if !slices.Equal(target.Selector, want[target.Name]) {
			t.Fatalf("%s selector = %v, want %v", target.Name, target.Selector, want[target.Name])
		}
	}
}

// A required label that no registered cluster advertises leaves nothing to
// cover, so TestMatrix fails rather than passing with zero suites.
// Verifies: E2E-CORE-30.05
func TestBuildMatrixFleetNoClusterOptedIn(t *testing.T) {
	fleet := buildMatrixFleet(fleetFixture(), "runtime/absent")
	if len(fleet.targets) != 0 {
		t.Fatalf("targets = %v, want none", targetNames(fleet))
	}
	if fleet.registered != 4 {
		t.Fatalf("registered = %d, want 4", fleet.registered)
	}
}

// A matrix suite sends its target's selector and never cluster_id.
// Verifies: E2E-CORE-30.01
func TestGatewayCreateRequestForSuiteMatrixTarget(t *testing.T) {
	target := matrixTarget{ID: "id-spoke2", Name: "spoke2", Selector: []string{"provider/ibm", "purpose/release-matrix", "managed-cluster/spoke2"}}
	s := &E2ESuite{driver: nameDriver{name: "openshift"}, matrixTarget: &target}

	got := decodeRequest(t, s.gatewayCreateRequestForSuite("e2e-gw"))
	if sel := placementSelector(t, got); !slices.Equal(sel, target.Selector) {
		t.Fatalf("selector = %v, want %v", sel, target.Selector)
	}
	if _, ok := got["cluster_id"]; ok {
		t.Fatalf("matrix wire payload must not contain cluster_id: %v", got)
	}
}
