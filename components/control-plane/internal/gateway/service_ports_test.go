package gateway

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// vendoredChartDir is the vendored OpenShell chart the controller image packages.
func vendoredChartDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// serviceValuesBuilders returns the values builders the reconciler uses for
// each workspace mode, built through newValuesBuilder.
func serviceValuesBuilders() map[string]*helm.ValuesBuilder {
	managed := NamespaceConfig{
		Name: "openshell-deadbeefdeadbeef",
		Gateway: GatewayConfig{
			WorkspaceMode: "managed",
			Image:         "quay.io/test/gateway:v1",
			AppDomain:     "apps.example.test",
			DiscoveryName: "openshell-deadbeefdeadbeef",
		},
	}
	shared := NamespaceConfig{
		Name:    "openshell-deadbeefdeadbeef",
		Gateway: GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/test/gateway:v1"},
	}
	operator := NamespaceConfig{
		Name:    "openshell-deadbeefdeadbeef",
		Gateway: GatewayConfig{WorkspaceMode: "operator", Image: "quay.io/test/gateway:v1"},
	}
	operatorOpts := ReconcileOpts{
		HasCertManager:            true,
		OperatorWorkspace:         &helm.OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway"},
		OperatorNamespaceLabelKey: "hypershell.io/gateway",
	}
	fullOpts := ReconcileOpts{
		HasCertManager:        true,
		IsOpenShift:           true,
		IngressBaseDomain:     "apps.example.com",
		SandboxRuntimeClass:   "kata",
		WorkspaceStorageClass: "fast",
		AllowedPodLabels:      []string{"app.kubernetes.io/name"},
	}
	return map[string]*helm.ValuesBuilder{
		"managed":                         newValuesBuilder(managed, ReconcileOpts{HasCertManager: true}, false, false, ""),
		"managed with deployment options": newValuesBuilder(managed, fullOpts, true, true, "extra-ca"),
		"shared":                          newValuesBuilder(shared, ReconcileOpts{HasCertManager: true}, false, false, ""),
		"operator":                        newValuesBuilder(operator, operatorOpts, false, false, ""),
	}
}

// TestNewValuesBuilder_LeavesServicePortUnset guards that the computed Helm
// values never set the chart's service.servicePort, and do not move the
// listener or http Service ports away from the reconciler's constants. The
// chart derives each sandbox's callback endpoint (grpc_endpoint) from the
// Service port, and the GRPCRoute, the sandbox HTTPRoute and the console URL use
// these numbers directly.
//
// Verifies: OSG-ROUT-13.03
func TestNewValuesBuilder_LeavesServicePortUnset(t *testing.T) {
	for mode, builder := range serviceValuesBuilders() {
		t.Run(mode, func(t *testing.T) {
			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}
			raw, present := values["service"]
			if !present {
				return // no service.* values: the chart defaults apply
			}
			service, ok := raw.(map[string]interface{})
			if !ok {
				t.Fatalf("values.service is %T, want map[string]interface{}", raw)
			}
			if got, set := service["servicePort"]; set {
				t.Errorf("service.servicePort = %v, want it unset", got)
			}
			if got, set := service["port"]; set && got != gatewayServiceGRPCPort && got != int(gatewayServiceGRPCPort) {
				t.Errorf("service.port = %v, want unset or %d", got, gatewayServiceGRPCPort)
			}
			if got, set := service["httpPort"]; set && got != gatewayServiceHTTPPort && got != int(gatewayServiceHTTPPort) {
				t.Errorf("service.httpPort = %v, want unset or %d", got, gatewayServiceHTTPPort)
			}
		})
	}
}

// TestGatewayServicePortsMatchChartDefaults checks the vendored chart's
// service.* defaults against the reconciler's route backend ports. It reads
// values.yaml directly, so it runs without a helm binary and fails when a
// re-vendor or a chart patch refresh moves a port.
//
// Verifies: OSG-ROUT-13.03
func TestGatewayServicePortsMatchChartDefaults(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(vendoredChartDir(t), "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var values struct {
		Service map[string]interface{} `json:"service"`
	}
	if err := yaml.Unmarshal(raw, &values); err != nil {
		t.Fatalf("parse chart values.yaml: %v", err)
	}
	if values.Service == nil {
		t.Fatal("chart values.yaml has no service block")
	}
	port := func(key string) int64 {
		t.Helper()
		v, ok := values.Service[key].(float64)
		if !ok {
			t.Fatalf("chart service.%s = %v, want a number", key, values.Service[key])
		}
		return int64(v)
	}
	if got := port("port"); got != gatewayServiceGRPCPort {
		t.Errorf("chart service.port = %d, want gatewayServiceGRPCPort (%d)", got, gatewayServiceGRPCPort)
	}
	if got := port("httpPort"); got != gatewayServiceHTTPPort {
		t.Errorf("chart service.httpPort = %d, want gatewayServiceHTTPPort (%d); see charts/patches/0001-service-http-port.patch", got, gatewayServiceHTTPPort)
	}
	if v, ok := values.Service["servicePort"]; ok && v != nil {
		t.Errorf("chart service.servicePort default = %v, want null so the Service exposes service.port", v)
	}
	if metrics := port("metricsPort"); metrics == gatewayServiceGRPCPort || metrics == gatewayServiceHTTPPort {
		t.Errorf("chart service.metricsPort = %d collides with a gateway Service port (grpc %d, http %d)", metrics, gatewayServiceGRPCPort, gatewayServiceHTTPPort)
	}
	if gatewayServiceGRPCPort == gatewayServiceHTTPPort {
		t.Errorf("gatewayServiceGRPCPort and gatewayServiceHTTPPort are both %d", gatewayServiceGRPCPort)
	}
}

// TestGatewayServicePortsRenderInChart renders the gateway Service from the
// vendored chart with the computed values and checks the grpc and http ports
// the reconciler's routes forward to.
//
// Verifies: OSG-ROUT-13.03
func TestGatewayServicePortsRenderInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart := vendoredChartDir(t)
	for mode, builder := range serviceValuesBuilders() {
		t.Run(mode, func(t *testing.T) {
			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}
			raw, err := json.Marshal(values)
			if err != nil {
				t.Fatal(err)
			}
			valuesFile := filepath.Join(t.TempDir(), "values.json")
			if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(helmBin, "template", "openshell-gateway", chart, "-f", valuesFile,
				"--set", "agentSandbox.preflight.enabled=false", "-s", "templates/service.yaml").CombinedOutput()
			if err != nil {
				t.Fatalf("helm template: %v\n%s", err, out)
			}
			var svc corev1.Service
			if err := yaml.Unmarshal(out, &svc); err != nil {
				t.Fatalf("parse rendered Service: %v\n%s", err, out)
			}
			ports := map[string]corev1.ServicePort{}
			for _, p := range svc.Spec.Ports {
				ports[p.Name] = p
			}
			for _, want := range []struct {
				name        string
				port        int64
				appProtocol string
			}{
				{name: "grpc", port: gatewayServiceGRPCPort, appProtocol: "grpc"},
				{name: "http", port: gatewayServiceHTTPPort, appProtocol: "http"},
			} {
				p, ok := ports[want.name]
				if !ok {
					t.Errorf("rendered Service has no %q port: %+v", want.name, svc.Spec.Ports)
					continue
				}
				if int64(p.Port) != want.port {
					t.Errorf("%s port = %d, want %d", want.name, p.Port, want.port)
				}
				if p.AppProtocol == nil || *p.AppProtocol != want.appProtocol {
					t.Errorf("%s appProtocol = %v, want %q", want.name, p.AppProtocol, want.appProtocol)
				}
				if p.TargetPort.String() != "grpc" {
					t.Errorf("%s targetPort = %s, want grpc", want.name, p.TargetPort.String())
				}
			}
		})
	}
}
