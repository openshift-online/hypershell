package helm

import "testing"

// Verifies: OSG-SVCX-04.02
func TestBuildSkipsServiceListenerWithoutCertManager(t *testing.T) {
	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode: "managed",
			Image:         "quay.io/test/gateway:latest",
			Route:         RouteConfig{Host: "gw-test.apps.example.com"},
			AppDomain:     "apps.example.test",
			DiscoveryName: "openshell-deadbeefdeadbeef",
		},
		Namespace:         "openshell-deadbeefdeadbeef",
		IngressBaseDomain: "apps.example.com",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("a missing cert-manager must not fail gateway provisioning: %v", err)
	}
	if got := appListener(values); got != nil {
		t.Fatalf("service listener rendered without cert-manager: %v", got)
	}
	builder.HasCertManager = true
	if values, err = builder.Build(); err != nil {
		t.Fatal(err)
	}
	if got := appListener(values); got == nil {
		t.Fatal("service listener not rendered with cert-manager")
	}
}

func appListener(values map[string]interface{}) interface{} {
	cfg, _ := values["gatewayConfig"].(map[string]interface{})
	return cfg["openshell.supervisor.app_listener"]
}
