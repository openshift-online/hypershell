package servicerouting

import (
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// discoveryEntries counts the named discovery entries in the list at path.
func discoveryEntries(values map[string]interface{}, path ...string) int {
	v, _ := helm.LookupValue(values, path...)
	list, _ := v.([]interface{})
	n := 0
	for _, e := range list {
		if m, ok := e.(map[string]interface{}); ok && m["name"] == "service-discovery" {
			n++
		}
	}
	return n
}

// The configuration-only change renders the reader form of the deployed
// chart, keeps that chart, is recognised as activated after a controller
// restart, and its withdrawal removes the form that is deployed. The proof
// requires the controller chart to equal the deployed chart, so the fake
// controller chart follows the case: a controller that bundles a newer chart
// reports chart_version_mismatch for an older gateway instead.
// Verifies: OSG-SVXT-07.01, OSG-SVCX-06.04
func TestExposureRendersTheReaderFormOfTheDeployedChart(t *testing.T) {
	for _, tc := range []struct {
		chart     string
		grantFile bool
	}{
		{"0.1.12-rhaiv.3+hs", true},
		{"0.1.13-rhaiv.1+hs", false},
	} {
		t.Run(tc.chart, func(t *testing.T) {
			rel := disabledRelease()
			rel.ChartVersion = tc.chart
			deps := newFakeExposureDeps(rel)
			out, err := ActivateExposure(t.Context(), deps, testExposure)
			if err != nil || out.State != ExposureEnabled || !out.Applied {
				t.Fatalf("outcome %+v err %v, want enabled and applied", out, err)
			}
			applied := deps.applied[0]
			grant, hasGrant := helm.LookupValue(applied, "gatewayConfig", "openshell.gateway.auth", "discovery_grants_file")
			discovery, hasDiscovery := helm.LookupValue(applied, "gatewayConfig", "openshell.gateway.mtls_auth", "discovery_enabled")
			if enabled, _ := helm.LookupValue(applied, "gatewayConfig", "openshell.gateway.mtls_auth", "enabled"); enabled != false {
				t.Errorf("mtls_auth.enabled = %v, want false", enabled)
			}
			mounts := discoveryEntries(applied, "server", "extraVolumeMounts")
			volumes := discoveryEntries(applied, "server", "extraVolumes")
			if tc.grantFile {
				if !hasGrant || grant != "/run/discovery/grants.json" || hasDiscovery || mounts != 1 || volumes != 1 {
					t.Fatalf("grant file form: grant %v discovery_enabled %v mounts %d volumes %d", grant, discovery, mounts, volumes)
				}
			} else if hasGrant || discovery != true || mounts != 0 || volumes != 0 {
				t.Fatalf("discovery certificate form: grant %v discovery_enabled %v mounts %d volumes %d", grant, discovery, mounts, volumes)
			}
			if deps.release.ChartVersion != tc.chart {
				t.Fatalf("chart moved to %s", deps.release.ChartVersion)
			}
			// A restarted controller finds the activation in the deployed
			// release and does not change it again.
			if ok, err := ExposureActivated(deps.release, testExposure); err != nil || !ok {
				t.Fatalf("activation after restart: %v %v, want activated", ok, err)
			}
			again, err := ActivateExposure(t.Context(), deps, testExposure)
			if err != nil || again.State != ExposureEnabled || again.Applied {
				t.Fatalf("second evaluation %+v err %v, want enabled without apply", again, err)
			}
			// Withdrawal removes whichever form is deployed.
			removedOut, err := DeactivateExposure(t.Context(), deps)
			if err != nil || removedOut.State != ExposureDisabled || !removedOut.Applied {
				t.Fatalf("withdrawal %+v err %v, want disabled and applied", removedOut, err)
			}
			removed := deps.applied[len(deps.applied)-1]
			if _, ok := helm.LookupValue(removed, "gatewayConfig", "openshell.gateway.auth", "discovery_grants_file"); ok {
				t.Error("withdrawal kept discovery_grants_file")
			}
			if _, ok := helm.LookupValue(removed, "gatewayConfig", "openshell.gateway.mtls_auth", "discovery_enabled"); ok {
				t.Error("withdrawal kept discovery_enabled")
			}
			if discoveryEntries(removed, "server", "extraVolumeMounts")+discoveryEntries(removed, "server", "extraVolumes") != 0 {
				t.Error("withdrawal kept the grant file volume or mount")
			}
		})
	}
}

// A deployed chart version that cannot be compared as SemVer leaves the
// reader form unknown: the outcome is unsupported with a reason naming the
// chart version, and nothing is applied.
// Verifies: OSG-SVXT-07.03
func TestUnreadableChartVersionAppliesNothing(t *testing.T) {
	for _, version := range []string{"", "not-semver", "v0.1.13-rhaiv.1", "0.0.0"} {
		t.Run(version, func(t *testing.T) {
			rel := disabledRelease()
			rel.ChartVersion = version
			deps := newFakeExposureDeps(rel)
			out, err := ActivateExposure(t.Context(), deps, testExposure)
			if out.State != ExposureUnsupported || out.Reason != ReasonChartVersionUnreadable || out.Retry || out.Applied {
				t.Fatalf("outcome %+v, want unsupported %s without retry", out, ReasonChartVersionUnreadable)
			}
			if err == nil || !strings.Contains(err.Error(), `"`+version+`"`) {
				t.Fatalf("error %v must name the chart version %q", err, version)
			}
			if len(deps.applied) != 0 {
				t.Fatalf("applied %d changes, want none", len(deps.applied))
			}
			if ok, err := ExposureActivated(rel, testExposure); err != nil || ok {
				t.Fatalf("activated %v %v, want not activated", ok, err)
			}
		})
	}
}
