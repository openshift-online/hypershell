package helm

import (
	"reflect"
	"testing"
)

// Verifies: OSG-SVCX-05
func TestRemoveServiceExposureValuesKeepsIdentityAndOtherKeys(t *testing.T) {
	values := map[string]interface{}{
		"server": map[string]interface{}{
			"extraVolumes": []interface{}{map[string]interface{}{"name": "token"}},
		},
		gatewayConfigKey: map[string]interface{}{
			openshellGatewaySectionKey: map[string]interface{}{"user_setting": "keep"},
		},
	}
	SetServiceExposureValues(values, ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: "gw"})
	RemoveServiceExposureValues(values)
	want := map[string]interface{}{
		"server": map[string]interface{}{
			"extraVolumes":      []interface{}{map[string]interface{}{"name": "token"}},
			"extraVolumeMounts": []interface{}{},
			"tls":               map[string]interface{}{"enableMtls": true, "clientCaSecretName": serviceReaderSecretName},
		},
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
}
