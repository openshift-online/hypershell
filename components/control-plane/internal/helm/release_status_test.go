package helm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func releaseWithRouting(status string, routing bool) *DeployedRelease {
	values := map[string]interface{}{}
	setNestedValue(values, routing, GatewayServiceRoutingPath...)
	return &DeployedRelease{Chart: "openshell-gateway", ChartVersion: "0.1.9", Status: status, Values: values}
}

// The confirmed value is known only for a settled revision. The rendering
// table decides from the last deployed revision: the previous deployed
// revision after a failed one, and unknown for a pending revision.
// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.03
func TestRoutingDecisionComesFromTheLastDeployedRevision(t *testing.T) {
	failedOverOn := releaseWithRouting("failed", false)
	failedOverOn.LastDeployed = releaseWithRouting("deployed", true)
	for _, tc := range []struct {
		name      string
		rel       *DeployedRelease
		confirmed RoutingSetting
		decision  RoutingSetting
	}{
		{"deployed off", releaseWithRouting("deployed", false), RoutingOff, RoutingOff},
		{"deployed on", releaseWithRouting("deployed", true), RoutingOn, RoutingOn},
		{"no status", releaseWithRouting("", false), RoutingOff, RoutingOff},
		// A failed upgrade to false keeps the previous deployed true.
		{"failed after deployed on", failedOverOn, RoutingUnknown, RoutingOn},
		{"failed without deployed revision", releaseWithRouting("failed", false), RoutingUnknown, RoutingUnknown},
		{"pending-upgrade", releaseWithRouting("pending-upgrade", false), RoutingUnknown, RoutingUnknown},
		{"pending-install", releaseWithRouting("pending-install", false), RoutingUnknown, RoutingUnknown},
		{"pending-rollback", releaseWithRouting("pending-rollback", false), RoutingUnknown, RoutingUnknown},
		{"missing", nil, RoutingUnknown, RoutingUnknown},
	} {
		if got := EffectiveGatewayServiceRouting(tc.rel); got != tc.confirmed {
			t.Errorf("%s: confirmed %v, want %v", tc.name, got, tc.confirmed)
		}
		if got := DecisionGatewayServiceRouting(tc.rel); got != tc.decision {
			t.Errorf("%s: decision %v, want %v", tc.name, got, tc.decision)
		}
	}
}

// fakeHelm writes a helm stand-in that serves a release whose newest
// revision 7 failed after revision 6 was deployed, and logs every call.
func fakeHelm(t *testing.T, newestStatus string) (*ShellClient, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, v interface{}) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	meta := func(revision int, status string) map[string]interface{} {
		return map[string]interface{}{"name": ReleaseName, "chart": "openshell-gateway", "version": "0.1.9", "namespace": "ns", "revision": revision, "status": status}
	}
	write("meta-7.json", meta(7, newestStatus))
	write("meta-6.json", meta(6, "deployed"))
	write("values-7.json", releaseWithRouting("", false).Values)
	write("values-6.json", releaseWithRouting("", true).Values)
	write("history.json", []map[string]interface{}{{"revision": 5, "status": "superseded"}, {"revision": 6, "status": "deployed"}, {"revision": 7, "status": newestStatus}})
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + dir + "/calls\n" +
		"case \"$*\" in\n" +
		"  history*) cat " + dir + "/history.json ;;\n" +
		"  \"get metadata \"*\"--revision 6\"*) cat " + dir + "/meta-6.json ;;\n" +
		"  \"get metadata \"*) cat " + dir + "/meta-7.json ;;\n" +
		"  \"get values \"*\"--revision 6\"*) cat " + dir + "/values-6.json ;;\n" +
		"  \"get values \"*\"--revision 7\"*) cat " + dir + "/values-7.json ;;\n" +
		"  *) echo \"unexpected $*\" >&2; exit 1 ;;\n" +
		"esac\n"
	bin := filepath.Join(dir, "helm")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &ShellClient{HelmBinary: bin}, filepath.Join(dir, "calls")
}

// Verifies: OSG-SVXT-01.01
func TestDeployedReleaseReadsTheLastDeployedRevisionAfterAFailure(t *testing.T) {
	c, calls := fakeHelm(t, "failed")
	rel, err := c.GetDeployedRelease(t.Context(), "ns")
	if err != nil {
		t.Fatal(err)
	}
	if rel.Revision != 7 || rel.Status != "failed" || rel.LastDeployed == nil || rel.LastDeployed.Revision != 6 {
		t.Fatalf("release %+v last deployed %+v", rel, rel.LastDeployed)
	}
	if EffectiveGatewayServiceRouting(rel) != RoutingUnknown || DecisionGatewayServiceRouting(rel) != RoutingOn {
		t.Fatalf("failed revision over deployed on: confirmed %v decision %v", EffectiveGatewayServiceRouting(rel), DecisionGatewayServiceRouting(rel))
	}
	log, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	// The newest values are read at the revision whose status was read.
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		if strings.HasPrefix(line, "get values") && !strings.Contains(line, "--revision") {
			t.Fatalf("values read without a revision: %q", line)
		}
	}

	// A pending revision has no settled value; history is not consulted.
	c, calls = fakeHelm(t, "pending-upgrade")
	rel, err = c.GetDeployedRelease(t.Context(), "ns")
	if err != nil {
		t.Fatal(err)
	}
	if rel.LastDeployed != nil || DecisionGatewayServiceRouting(rel) != RoutingUnknown {
		t.Fatalf("pending revision: last deployed %+v decision %v", rel.LastDeployed, DecisionGatewayServiceRouting(rel))
	}
	if log, _ = os.ReadFile(calls); strings.Contains(string(log), "history") {
		t.Fatal("history read for a pending revision")
	}
}
