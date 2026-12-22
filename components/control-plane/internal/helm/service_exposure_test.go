package helm

import (
	"reflect"
	"testing"
)

// Verifies: OSG-SVCX-05
func TestRemoveServiceExposureValuesKeepsIdentityAndOtherKeys(t *testing.T) {
	for _, grantFile := range []bool{false, true} {
		name := "discovery certificate"
		if grantFile {
			name = "grant file"
		}
		t.Run(name, func(t *testing.T) {
			values := map[string]interface{}{
				"server": map[string]interface{}{
					"extraVolumes": []interface{}{map[string]interface{}{"name": "token"}},
				},
				gatewayConfigKey: map[string]interface{}{
					openshellGatewaySectionKey: map[string]interface{}{"user_setting": "keep"},
				},
			}
			SetServiceExposureValues(values, ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: "gw", DiscoveryGrantFile: grantFile})
			RemoveServiceExposureValues(values)
			server := map[string]interface{}{
				"extraVolumes": []interface{}{map[string]interface{}{"name": "token"}},
				"tls":          map[string]interface{}{"enableMtls": true, "clientCaSecretName": serviceReaderSecretName},
			}
			if grantFile {
				// An owned list stays a list, possibly empty.
				server["extraVolumeMounts"] = []interface{}{}
			}
			want := map[string]interface{}{
				"server":      server,
				"certManager": map[string]interface{}{"clientCaFromServerTlsSecret": false},
				gatewayConfigKey: map[string]interface{}{
					openshellGatewaySectionKey:    map[string]interface{}{"user_setting": "keep", "name": "gw"},
					"openshell.gateway.mtls_auth": map[string]interface{}{"enabled": false},
				},
			}
			if !reflect.DeepEqual(values, want) {
				t.Fatalf("after removal:\n%v\nwant:\n%v", values, want)
			}
			// Idempotent, and a gateway without the keys is unchanged.
			RemoveServiceExposureValues(values)
			if !reflect.DeepEqual(values, want) {
				t.Fatalf("second removal changed values: %v", values)
			}
		})
	}
}

// The discovery certificate form sets discovery_enabled next to a disabled
// user mTLS setting, and loads no grant file.
// Verifies: OSG-SVCX-06.04
func TestSetServiceExposureValuesDiscoveryCertificate(t *testing.T) {
	values := map[string]interface{}{}
	SetServiceExposureValues(values, ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: "gw"})
	if v, _ := lookupNested(values, gatewayConfigKey, "openshell.gateway.mtls_auth", "discovery_enabled"); v != true {
		t.Errorf("discovery_enabled = %v, want true", v)
	}
	if v, ok := lookupNested(values, gatewayConfigKey, "openshell.gateway.mtls_auth", "enabled"); !ok || v != false {
		t.Errorf("mtls_auth.enabled = %v, want false", v)
	}
	if _, ok := lookupNested(values, gatewayConfigKey, "openshell.gateway.auth"); ok {
		t.Error("discovery certificate form must not render [openshell.gateway.auth]")
	}
	for _, p := range [][]string{{"server", "extraVolumes"}, {"server", "extraVolumeMounts"}} {
		if v, ok := lookupNested(values, p...); ok {
			t.Errorf("%v = %v, want no grant file volume or mount", p, v)
		}
	}
	if v, _ := lookupNested(values, "server", "tls", "clientCaSecretName"); v != serviceReaderSecretName {
		t.Errorf("client CA Secret = %v, want %s: the gateway verifies the reader against it", v, serviceReaderSecretName)
	}
}

// The grant file form for a gateway on an older chart mounts the grant and
// does not set discovery_enabled, which that release rejects.
// Verifies: OSG-SVXT-07.01
func TestSetServiceExposureValuesGrantFile(t *testing.T) {
	values := map[string]interface{}{}
	SetServiceExposureValues(values, ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: "gw", DiscoveryGrantFile: true})
	if v, _ := lookupNested(values, gatewayConfigKey, "openshell.gateway.auth", "discovery_grants_file"); v != "/run/discovery/grants.json" {
		t.Errorf("discovery_grants_file = %v", v)
	}
	if _, ok := lookupNested(values, gatewayConfigKey, "openshell.gateway.mtls_auth", "discovery_enabled"); ok {
		t.Error("grant file form must not set discovery_enabled")
	}
	if v, ok := lookupNested(values, gatewayConfigKey, "openshell.gateway.mtls_auth", "enabled"); !ok || v != false {
		t.Errorf("mtls_auth.enabled = %v, want false", v)
	}
	mounts, _ := lookupNested(values, "server", "extraVolumeMounts")
	want := []interface{}{map[string]interface{}{"name": serviceDiscoveryEntryName, "mountPath": "/run/discovery", "readOnly": true}}
	if !reflect.DeepEqual(mounts, want) {
		t.Errorf("extraVolumeMounts = %v, want the read-only grant mount", mounts)
	}
}

// The form follows the deployed chart version as SemVer without build
// metadata; a missing, non-SemVer or unstamped version is an error that
// names it.
// Verifies: OSG-SVXT-07.01, OSG-SVXT-07.02, OSG-SVXT-07.03
func TestDiscoveryGrantFileForChart(t *testing.T) {
	for version, want := range map[string]bool{
		"0.1.12-rhaiv.3+hs":  true,
		"0.1.12-rhaiv.3":     true,
		"0.1.9":              true,
		"0.1.13-rhaiv.0+hs":  true,
		"0.1.13-alpha":       true,
		"0.1.13-rhaiv.1+hs":  false,
		"0.1.13-rhaiv.1":     false,
		"0.1.13-rhaiv.10+hs": false,
		"0.1.13":             false,
		"0.1.14-rhaiv.1+hs":  false,
		"0.2.0":              false,
	} {
		got, err := DiscoveryGrantFileForChart(version)
		if err != nil || got != want {
			t.Errorf("DiscoveryGrantFileForChart(%q) = %v, %v; want %v", version, got, err, want)
		}
	}
	for _, version := range []string{"", "v0.1.13-rhaiv.1", "0.1", "latest", "0.0.0", "0.0.0+hs"} {
		if _, err := DiscoveryGrantFileForChart(version); err == nil {
			t.Errorf("DiscoveryGrantFileForChart(%q) accepted an unreadable version", version)
		}
	}
}
