package helm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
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
// revision after a failed one, and after a pending one only when the pending
// revision attempted the same value.
// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.03, OSG-SVXT-01.08
func TestRoutingDecisionComesFromTheLastDeployedRevision(t *testing.T) {
	failedOverOn := releaseWithRouting("failed", false)
	failedOverOn.LastDeployed = releaseWithRouting("deployed", true)
	pendingSame := releaseWithRouting("pending-upgrade", true)
	pendingSame.LastDeployed = releaseWithRouting("deployed", true)
	pendingOther := releaseWithRouting("pending-upgrade", false)
	pendingOther.LastDeployed = releaseWithRouting("deployed", true)
	rollbackSame := releaseWithRouting("pending-rollback", false)
	rollbackSame.LastDeployed = releaseWithRouting("deployed", false)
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
		{"pending-upgrade without deployed revision", releaseWithRouting("pending-upgrade", false), RoutingUnknown, RoutingUnknown},
		// An interrupted upgrade that attempted the deployed value runs it.
		{"pending-upgrade attempting the deployed value", pendingSame, RoutingUnknown, RoutingOn},
		{"pending-upgrade attempting another value", pendingOther, RoutingUnknown, RoutingUnknown},
		{"pending-rollback attempting the deployed value", rollbackSame, RoutingUnknown, RoutingOff},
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

// fakeRevision is one revision served by fakeHelmHistory.
type fakeRevision struct {
	revision int
	status   string
	// routing is the explicit routing value; nil leaves it to the chart.
	routing *bool
	chart   string
}

// fakeHelm writes a helm stand-in that serves a release whose newest
// revision 7 has newestStatus (attempting routing off) after revision 6 was
// deployed with routing on, and logs every call.
func fakeHelm(t *testing.T, newestStatus string) (*ShellClient, string) {
	t.Helper()
	on, off := true, false
	return fakeHelmHistory(t, []fakeRevision{
		{revision: 5, status: "superseded", routing: &on},
		{revision: 6, status: "deployed", routing: &on},
		{revision: 7, status: newestStatus, routing: &off},
	})
}

// fakeHelmHistory writes a helm stand-in that serves revisions (the last is
// the newest) and logs every call.
func fakeHelmHistory(t *testing.T, revisions []fakeRevision) (*ShellClient, string) {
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
	var history []map[string]interface{}
	cases := ""
	for i, r := range revisions {
		chart := r.chart
		if chart == "" {
			chart = "0.1.9"
		}
		values := map[string]interface{}{}
		if r.routing != nil {
			setNestedValue(values, *r.routing, GatewayServiceRoutingPath...)
		}
		n := strconv.Itoa(r.revision)
		write("meta-"+n+".json", map[string]interface{}{"name": ReleaseName, "chart": "openshell-gateway", "version": chart, "namespace": "ns", "revision": r.revision, "status": r.status})
		write("values-"+n+".json", values)
		history = append(history, map[string]interface{}{"revision": r.revision, "status": r.status})
		cases += "  \"get metadata \"*\"--revision " + n + "\") cat " + dir + "/meta-" + n + ".json ;;\n" +
			"  \"get values \"*\"--revision " + n + "\"*) cat " + dir + "/values-" + n + ".json ;;\n"
		if i == len(revisions)-1 {
			cases += "  \"get metadata \"*) cat " + dir + "/meta-" + n + ".json ;;\n"
		}
	}
	write("history.json", history)
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + dir + "/calls\n" +
		"case \"$*\" in\n" +
		"  history*) cat " + dir + "/history.json ;;\n" +
		cases +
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

	// An interrupted upgrade reads the last deployed revision too. It
	// attempted another value, so the decision stays unknown.
	c, _ = fakeHelm(t, "pending-upgrade")
	rel, err = c.GetDeployedRelease(t.Context(), "ns")
	if err != nil {
		t.Fatal(err)
	}
	if rel.LastDeployed == nil || rel.LastDeployed.Revision != 6 || rel.NeverDeployed || DecisionGatewayServiceRouting(rel) != RoutingUnknown {
		t.Fatalf("pending revision: last deployed %+v decision %v", rel.LastDeployed, DecisionGatewayServiceRouting(rel))
	}
}

// A failed or interrupted first install never reached deployed. The read
// reports it and the routing value that every attempt rendered.
// Verifies: OSG-SVXT-01.08
func TestDeployedReleaseReportsANeverDeployedInstall(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name      string
		revisions []fakeRevision
		want      RoutingSetting
	}{
		{"pending first install off", []fakeRevision{{revision: 1, status: "pending-install", routing: &off}}, RoutingOff},
		{"failed first install off", []fakeRevision{{revision: 1, status: "failed", routing: &off}}, RoutingOff},
		{"failed first install on", []fakeRevision{{revision: 1, status: "failed", routing: &on}}, RoutingOn},
		{"chart default off", []fakeRevision{{revision: 1, status: "pending-install", chart: "0.1.12"}}, RoutingOff},
		{"retries agree", []fakeRevision{{revision: 1, status: "failed", routing: &off}, {revision: 2, status: "pending-upgrade", routing: &off}}, RoutingOff},
		{"retries disagree", []fakeRevision{{revision: 1, status: "failed", routing: &on}, {revision: 2, status: "failed", routing: &off}}, RoutingUnknown},
		// An earlier attempt counts only with an explicit value.
		{"earlier attempt on the chart default", []fakeRevision{{revision: 1, status: "failed", chart: "0.1.12"}, {revision: 2, status: "failed", routing: &off}}, RoutingUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := fakeHelmHistory(t, tc.revisions)
			rel, err := c.GetDeployedRelease(t.Context(), "ns")
			if err != nil {
				t.Fatal(err)
			}
			if !rel.NeverDeployed || rel.LastDeployed != nil || rel.AttemptedRouting != tc.want {
				t.Fatalf("never deployed %v, last deployed %+v, attempted %v, want %v", rel.NeverDeployed, rel.LastDeployed, rel.AttemptedRouting, tc.want)
			}
			if DecisionGatewayServiceRouting(rel) != RoutingUnknown {
				t.Fatalf("a never deployed release has no deployed value, got %v", DecisionGatewayServiceRouting(rel))
			}
		})
	}
}
