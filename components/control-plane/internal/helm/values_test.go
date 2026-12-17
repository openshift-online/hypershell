package helm

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// TestBuild_IngressExposure checks the Helm values set when the gateway is
// exposed through the Kubernetes Gateway API. The reconciler owns the GRPCRoute
// and BackendTLSPolicy, so the chart's own templates stay disabled. The Gateway
// proxy cannot present client certificates, so server mTLS is turned off.
func TestBuild_IngressExposure(t *testing.T) {
	nested := func(m map[string]interface{}, path ...string) interface{} {
		var cur interface{} = m
		for _, k := range path {
			mm, ok := cur.(map[string]interface{})
			if !ok {
				return nil
			}
			cur = mm[k]
		}
		return cur
	}

	tests := []struct {
		name             string
		wantMtlsDisabled bool
	}{
		{
			name:             "ingress disables server mTLS",
			wantMtlsDisabled: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builder := ValuesBuilder{
				Gateway: GatewayConfig{
					WorkspaceMode: "shared",
					Image:         "quay.io/test/gateway:latest",
					Route:         RouteConfig{Host: "gw-test.apps.example.com"},
				},
				Namespace:         "test-ns",
				HasCertManager:    true,
				IngressBaseDomain: "apps.example.com",
			}

			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}

			mtlsDisabled := nested(values, "server", "tls", "enableMtls") == false
			if mtlsDisabled != tc.wantMtlsDisabled {
				t.Errorf("server.tls.enableMtls=false is %v, want %v (got value %v)",
					mtlsDisabled, tc.wantMtlsDisabled, nested(values, "server", "tls", "enableMtls"))
			}

			if got := nested(values, "grpcRoute", "enabled"); got != false {
				t.Errorf("grpcRoute.enabled = %v, want false (the reconciler owns the GRPCRoute)", got)
			}
		})
	}
}

func TestBuild_TrustedCAConfigMapName(t *testing.T) {
	tests := []struct {
		name         string
		hasTrustedCA bool
		oidcIssuer   string
		wantPresent  bool
	}{
		{
			name:         "present when HasTrustedCA and OIDC configured",
			hasTrustedCA: true,
			oidcIssuer:   "https://keycloak.example.com/realms/test",
			wantPresent:  true,
		},
		{
			name:         "absent when HasTrustedCA is false",
			hasTrustedCA: false,
			oidcIssuer:   "https://keycloak.example.com/realms/test",
			wantPresent:  false,
		},
		{
			name:         "absent when OIDC issuer is empty",
			hasTrustedCA: true,
			oidcIssuer:   "",
			wantPresent:  false,
		},
		{
			name:         "absent when both false and empty",
			hasTrustedCA: false,
			oidcIssuer:   "",
			wantPresent:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builder := ValuesBuilder{
				Gateway: GatewayConfig{
					WorkspaceMode: "shared",
					Image:         "quay.io/test/gateway:latest",
					OIDC:          OIDCConfig{Issuer: tc.oidcIssuer},
				},
				Namespace:    "test-ns",
				HasTrustedCA: tc.hasTrustedCA,
			}

			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}

			server, _ := values["server"].(map[string]interface{})
			var caName interface{}
			if server != nil {
				if oidc, ok := server["oidc"].(map[string]interface{}); ok {
					caName = oidc["caConfigMapName"]
				}
			}

			if tc.wantPresent {
				if caName != "gateway-trusted-ca" {
					t.Errorf("expected caConfigMapName=%q, got %v", "gateway-trusted-ca", caName)
				}
			} else {
				if caName != nil {
					t.Errorf("expected caConfigMapName to be absent, got %v", caName)
				}
			}
		})
	}
}

// TestBuild_GatewayResources guards that the gateway container always gets
// explicit requests and limits (the upstream chart defaults to `resources: {}`,
// which leaves the gateway BestEffort), and that a GATEWAY_RESOURCES override
// replaces the defaults.
func TestBuild_GatewayResources(t *testing.T) {
	override, err := ParseGatewayResources(`{"limits":{"memory":"2Gi"}}`)
	if err != nil {
		t.Fatalf("ParseGatewayResources: %v", err)
	}

	tests := []struct {
		name      string
		resources *corev1.ResourceRequirements
		want      map[string]interface{}
	}{
		{
			name: "defaults when unset",
			want: map[string]interface{}{
				"requests": map[string]interface{}{"cpu": "100m", "memory": "512Mi"},
				"limits":   map[string]interface{}{"cpu": "500m", "memory": "1Gi"},
			},
		},
		{
			name:      "override replaces defaults",
			resources: &override,
			want: map[string]interface{}{
				"limits": map[string]interface{}{"memory": "2Gi"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builder := ValuesBuilder{
				Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/test/gateway:latest"},
				Namespace: "test-ns",
				Resources: tc.resources,
			}

			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}
			if !reflect.DeepEqual(values["resources"], tc.want) {
				t.Errorf("resources = %#v, want %#v", values["resources"], tc.want)
			}
		})
	}
}

func TestParseGatewayResources(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr string
	}{
		{name: "requests and limits", raw: `{"requests":{"cpu":"100m","memory":"512Mi"},"limits":{"cpu":"500m","memory":"1Gi"}}`},
		{name: "memory limit only", raw: `{"limits":{"memory":"1Gi"}}`},
		{name: "invalid JSON", raw: `{"limits":`, wantErr: "parse resources JSON"},
		{name: "unknown field", raw: `{"limit":{"memory":"1Gi"}}`, wantErr: "unknown field"},
		{name: "invalid quantity", raw: `{"limits":{"memory":"lots"}}`, wantErr: "parse resources JSON"},
		{name: "trailing data", raw: `{"limits":{"memory":"1Gi"}} {}`, wantErr: "unexpected data"},
		{name: "empty object", raw: `{}`, wantErr: "limits.memory is required"},
		{name: "no memory limit", raw: `{"limits":{"cpu":"1"}}`, wantErr: "limits.memory is required"},
		{name: "request exceeds limit", raw: `{"requests":{"memory":"2Gi"},"limits":{"memory":"1Gi"}}`, wantErr: "exceeds limits.memory"},
		{name: "zero limit", raw: `{"limits":{"memory":"0"}}`, wantErr: "must be positive"},
		{name: "negative request", raw: `{"requests":{"cpu":"-1"},"limits":{"memory":"1Gi"}}`, wantErr: "must not be negative"},
		{name: "claims", raw: `{"limits":{"memory":"1Gi"},"claims":[{"name":"gpu"}]}`, wantErr: "claims are not supported"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseGatewayResources(tc.raw)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

// TestBuild_ImageDigestPreservation locks in OSG-HELM-05: the values builder
// parses each image reference into registry/repository/tag/digest, preserves an
// explicitly configured digest, never falls back to a tag or "latest" for a
// digest-only reference, handles a registry port, and reports a malformed
// reference as a validation error.
// Verifies: OSG-HELM-05.01, OSG-HELM-05.02, OSG-HELM-05.03, OSG-HELM-05.04, OSG-HELM-05.05, OSG-HELM-05.06
func TestBuild_ImageDigestPreservation(t *testing.T) {
	const digest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"

	nested := func(m map[string]interface{}, path ...string) interface{} {
		var cur interface{} = m
		for _, k := range path {
			mm, ok := cur.(map[string]interface{})
			if !ok {
				return nil
			}
			cur = mm[k]
		}
		return cur
	}

	t.Run("tag-only keeps working and sets no digest (05.01)", func(t *testing.T) {
		builder := ValuesBuilder{
			Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/opendatahub/odh-openshell-gateway:v0.1.5"},
			Namespace: "test-ns",
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		if got := nested(values, "gateway", "image", "registry"); got != "quay.io" {
			t.Errorf("gateway.image.registry = %v, want quay.io", got)
		}
		if got := nested(values, "gateway", "image", "repository"); got != "opendatahub/odh-openshell-gateway" {
			t.Errorf("gateway.image.repository = %v, want opendatahub/odh-openshell-gateway", got)
		}
		if got := nested(values, "gateway", "image", "tag"); got != "v0.1.5" {
			t.Errorf("gateway.image.tag = %v, want v0.1.5", got)
		}
		if got := nested(values, "gateway", "image", "digest"); got != nil {
			t.Errorf("gateway.image.digest should be absent, got %v", got)
		}
	})

	t.Run("tag-plus-digest carries the digest (05.02)", func(t *testing.T) {
		builder := ValuesBuilder{
			Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/opendatahub/odh-openshell-gateway:v0.1.5@" + digest},
			Namespace: "test-ns",
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		if got := nested(values, "gateway", "image", "digest"); got != digest {
			t.Errorf("gateway.image.digest = %v, want %v", got, digest)
		}
	})

	t.Run("digest-only never falls back to a tag (05.03)", func(t *testing.T) {
		builder := ValuesBuilder{
			Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/opendatahub/odh-openshell-gateway@" + digest},
			Namespace: "test-ns",
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		if got := nested(values, "gateway", "image", "digest"); got != digest {
			t.Errorf("gateway.image.digest = %v, want %v", got, digest)
		}
		if got := nested(values, "gateway", "image", "tag"); got != nil {
			t.Errorf("gateway.image.tag should be absent for a digest-only reference, got %v", got)
		}
	})

	t.Run("registry port is parsed correctly (05.04)", func(t *testing.T) {
		builder := ValuesBuilder{
			Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "registry.example:5000/openshell/gateway:v1@" + digest},
			Namespace: "test-ns",
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		if got := nested(values, "gateway", "image", "registry"); got != "registry.example:5000" {
			t.Errorf("gateway.image.registry = %v, want registry.example:5000", got)
		}
		if got := nested(values, "gateway", "image", "repository"); got != "openshell/gateway" {
			t.Errorf("gateway.image.repository = %v, want openshell/gateway", got)
		}
		if got := nested(values, "gateway", "image", "digest"); got != digest {
			t.Errorf("gateway.image.digest = %v, want %v", got, digest)
		}
	})

	t.Run("digest preserved for supervisor and sandbox-runtime (05.05)", func(t *testing.T) {
		builder := ValuesBuilder{
			Gateway: GatewayConfig{
				WorkspaceMode:       "shared",
				Image:               "quay.io/test/gateway:v1",
				SupervisorImage:     "quay.io/test/supervisor@" + digest,
				SandboxRuntimeImage: "quay.io/test/sandbox@" + digest,
			},
			Namespace: "test-ns",
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		if got := nested(values, "supervisor", "image", "digest"); got != digest {
			t.Errorf("supervisor.image.digest = %v, want %v", got, digest)
		}
		if got := nested(values, "sandboxRuntime", "image", "digest"); got != digest {
			t.Errorf("sandboxRuntime.image.digest = %v, want %v", got, digest)
		}
	})

	t.Run("malformed reference is a validation error (05.06)", func(t *testing.T) {
		builder := ValuesBuilder{
			Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/Invalid Image:tag"},
			Namespace: "test-ns",
		}
		_, err := builder.Build()
		if err == nil {
			t.Fatalf("Build() succeeded for a malformed image reference, want error")
		}
		if !strings.Contains(err.Error(), "quay.io/Invalid Image:tag") {
			t.Errorf("error %q does not name the invalid reference", err)
		}
	})
}

// TestBuild_ImageDigestRendersInChart guards the value path end-to-end: a
// configured digest on the gateway, supervisor and sandbox-runtime images must
// survive through the vendored chart to the rendered image references, including
// gateway-image consumers such as the certificate-generation job. A key the
// chart does not read silently no-ops, dropping back to a tag or the chart app
// version. Skipped without a helm binary.
// Verifies: OSG-HELM-05.02, OSG-HELM-05.05
func TestBuild_ImageDigestRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatalf("resolve chart path: %v", err)
	}

	const (
		gwDigest   = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		supDigest  = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
		sandDigest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	)

	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode:       "shared",
			Image:               "quay.io/test/gateway:v1@" + gwDigest,
			SupervisorImage:     "quay.io/test/supervisor:v1@" + supDigest,
			SandboxRuntimeImage: "quay.io/test/sandbox:v1@" + sandDigest,
		},
		Namespace: "test-ns",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal values: %v", err)
	}
	valuesFile := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}

	out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
		"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	rendered := string(out)

	// The gateway image (used by the workload and the certgen job) must render
	// with the digest and must not fall back to the tag.
	gatewayRef := "quay.io/test/gateway@" + gwDigest
	if !strings.Contains(rendered, gatewayRef) {
		t.Errorf("rendered chart does not carry the gateway digest %q", gatewayRef)
	}
	if strings.Contains(rendered, "quay.io/test/gateway:v1") {
		t.Errorf("rendered chart uses the gateway tag instead of the digest")
	}
	// The supervisor and sandbox-runtime references reach the gateway config with
	// their digests.
	if want := `supervisor_image = "quay.io/test/supervisor@` + supDigest + `"`; !strings.Contains(rendered, want) {
		t.Errorf("rendered chart does not carry the supervisor digest %q", want)
	}
	if want := `sandbox_runtime_image = "quay.io/test/sandbox@` + sandDigest + `"`; !strings.Contains(rendered, want) {
		t.Errorf("rendered chart does not carry the sandbox runtime digest %q", want)
	}
}

// TestBuild_SandboxRuntimeImage locks in that the sandbox runtime image is
// pinned alongside the supervisor. The two speak a versioned boundary protocol;
// leaving the runtime to the chart default (a moving upstream tag) skews it from
// the pinned supervisor and sandboxes never leave Provisioning.
func TestBuild_SandboxRuntimeImage(t *testing.T) {
	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode:       "shared",
			Image:               "quay.io/test/gateway:v1",
			SupervisorImage:     "quay.io/test/supervisor:v1",
			SandboxRuntimeImage: "quay.io/test/sandbox:v1",
		},
		Namespace: "test-ns",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	want := map[string]interface{}{"registry": "quay.io", "repository": "test/sandbox", "tag": "v1"}
	runtime, _ := values["sandboxRuntime"].(map[string]interface{})
	if got := runtime["image"]; !reflect.DeepEqual(got, want) {
		t.Errorf("sandboxRuntime.image = %#v, want %#v", got, want)
	}

	builder.Gateway.SandboxRuntimeImage = ""
	values, err = builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	if _, ok := values["sandboxRuntime"]; ok {
		t.Errorf("sandboxRuntime set without an image: %#v", values["sandboxRuntime"])
	}
}

// TestBuild_SandboxRuntimeClass verifies that a non-empty SandboxRuntimeClass
// sets server.defaultRuntimeClassName in the built values and that an empty
// value omits the key entirely (so the chart omits runtimeClassName from sandbox pods).
func TestBuild_SandboxRuntimeClass(t *testing.T) {
	nested := func(m map[string]interface{}, path ...string) interface{} {
		var cur interface{} = m
		for _, k := range path {
			mm, ok := cur.(map[string]interface{})
			if !ok {
				return nil
			}
			cur = mm[k]
		}
		return cur
	}

	builder := ValuesBuilder{
		Gateway:             GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/test/gateway:v1"},
		Namespace:           "test-ns",
		SandboxRuntimeClass: "kata",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	if got := nested(values, "server", "defaultRuntimeClassName"); got != "kata" {
		t.Errorf("server.defaultRuntimeClassName = %v, want %q", got, "kata")
	}

	builder.SandboxRuntimeClass = ""
	values, err = builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	if got := nested(values, "server", "defaultRuntimeClassName"); got != nil {
		t.Errorf("server.defaultRuntimeClassName present when SandboxRuntimeClass is empty: %v", got)
	}
}

// TestBuild_SandboxRuntimeClassRendersInChart guards the value path end-to-end:
// renders the vendored chart with SandboxRuntimeClass set and asserts
// default_runtime_class_name reaches the gateway config. Skipped without helm.
func TestBuild_SandboxRuntimeClassRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatalf("resolve chart path: %v", err)
	}

	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode:   "shared",
			Image:           "quay.io/test/gateway:v1",
			SupervisorImage: "quay.io/test/supervisor:v1",
		},
		Namespace:           "test-ns",
		SandboxRuntimeClass: "kata",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal values: %v", err)
	}
	valuesFile := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}

	out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
		"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	want := `default_runtime_class_name = "kata"`
	if !strings.Contains(string(out), want) {
		t.Errorf("rendered chart does not contain %q", want)
	}
}

// TestBuild_WorkspaceStorageClass locks in that the sandbox workspace
// StorageClass is deployment-wide and mode-independent (OSG-CORE-22): unset
// renders no server.workspaceStorageClass key so new claims use the cluster
// default class, a set value renders for a managed, shared and operator gateway
// alike, and the gateway data StorageClass is never set because the gateway is a
// Deployment with no data claim (OSG-DBS-06).
//
// Verifies: OSG-CORE-22.01, OSG-CORE-22.02
func TestBuild_WorkspaceStorageClass(t *testing.T) {
	operatorWorkspace := &OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway"}
	const class = "ibmc-vpc-block-metro-10iops-tier"

	tests := []struct {
		name    string
		builder ValuesBuilder
		want    string // empty means the key must be absent
	}{
		{
			name:    "managed gateway, setting unset omits the key",
			builder: ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed"}},
		},
		{
			name: "operator gateway, setting unset omits the key",
			builder: ValuesBuilder{
				Gateway:                     GatewayConfig{WorkspaceMode: "operator"},
				OperatorWorkspace:           operatorWorkspace,
				OperatorNamespaceLabelKey:   operatorWorkspace.NamespaceLabelKey,
				OperatorSandboxRuntimeClass: "kata",
			},
		},
		{
			name: "managed gateway renders the configured class",
			builder: ValuesBuilder{
				Gateway:               GatewayConfig{WorkspaceMode: "managed"},
				WorkspaceStorageClass: class,
			},
			want: class,
		},
		{
			name: "shared gateway renders the configured class",
			builder: ValuesBuilder{
				Gateway:               GatewayConfig{WorkspaceMode: "shared"},
				WorkspaceStorageClass: class,
			},
			want: class,
		},
		{
			name: "operator gateway renders the configured class",
			builder: ValuesBuilder{
				Gateway:                     GatewayConfig{WorkspaceMode: "operator"},
				OperatorWorkspace:           operatorWorkspace,
				OperatorNamespaceLabelKey:   operatorWorkspace.NamespaceLabelKey,
				OperatorSandboxRuntimeClass: "kata",
				WorkspaceStorageClass:       class,
			},
			want: class,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builder := tc.builder
			builder.Namespace = "openshell-deadbeefdeadbeef"
			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}
			server, _ := values["server"].(map[string]interface{})
			if server == nil {
				t.Fatalf("values carry no server block: %v", values)
			}
			got, present := server["workspaceStorageClass"]
			if tc.want == "" {
				if present {
					t.Fatalf("server.workspaceStorageClass = %v, want the key omitted", got)
				}
			} else if got != tc.want {
				t.Fatalf("server.workspaceStorageClass = %v, want %q", got, tc.want)
			}
			if data, present := server["dataStorageClass"]; present {
				t.Errorf("server.dataStorageClass = %v, want the key never set", data)
			}
		})
	}
}

// TestBuild_WorkspaceStorageClassRendersInChart guards the value path
// end-to-end: the vendored chart must render the configured class as
// workspace_storage_class in gateway.toml, and omit it when unset, for a
// managed and an operator gateway. Skipped without a helm binary.
//
// Verifies: OSG-CORE-22.01, OSG-CORE-22.02
func TestBuild_WorkspaceStorageClassRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatalf("resolve chart path: %v", err)
	}
	operatorWorkspace := &OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway"}
	render := func(t *testing.T, builder ValuesBuilder) string {
		t.Helper()
		builder.Namespace = "openshell-deadbeefdeadbeef"
		builder.Gateway.Image = "quay.io/test/gateway:v1"
		builder.Gateway.SupervisorImage = "quay.io/test/supervisor:v1"
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatalf("marshal values: %v", err)
		}
		valuesFile := filepath.Join(t.TempDir(), "values.json")
		if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
			t.Fatalf("write values: %v", err)
		}
		out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
			"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
		if err != nil {
			t.Fatalf("helm template: %v\n%s", err, out)
		}
		return string(out)
	}

	const want = `workspace_storage_class = "ibmc-vpc-block-metro-10iops-tier"`
	for _, tc := range []struct {
		name    string
		builder ValuesBuilder
	}{
		{name: "managed", builder: ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed"}}},
		{name: "operator", builder: ValuesBuilder{
			Gateway:                     GatewayConfig{WorkspaceMode: "operator"},
			OperatorWorkspace:           operatorWorkspace,
			OperatorNamespaceLabelKey:   operatorWorkspace.NamespaceLabelKey,
			OperatorSandboxRuntimeClass: "kata",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if out := render(t, tc.builder); strings.Contains(out, "workspace_storage_class") {
				t.Errorf("unset setting rendered workspace_storage_class")
			}
			tc.builder.WorkspaceStorageClass = "ibmc-vpc-block-metro-10iops-tier"
			if out := render(t, tc.builder); !strings.Contains(out, want) {
				t.Errorf("rendered chart does not contain %q", want)
			}
		})
	}
}

// TestBuild_SandboxRuntimeImageRendersInChart guards the value path itself: a
// key the chart does not read silently no-ops, which leaves the runtime on the
// moving chart default. It renders the vendored chart with the builder's values
// and asserts the pin reaches the gateway config. Skipped without a helm binary.
func TestBuild_SandboxRuntimeImageRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatalf("resolve chart path: %v", err)
	}

	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode:       "shared",
			Image:               "quay.io/test/gateway:v1",
			SupervisorImage:     "quay.io/test/supervisor:v1",
			SandboxRuntimeImage: "quay.io/test/sandbox:v1",
		},
		Namespace: "test-ns",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal values: %v", err)
	}
	valuesFile := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}

	// The Agent Sandbox preflight needs a live cluster; disable it for offline rendering.
	out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
		"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	want := `sandbox_runtime_image = "quay.io/test/sandbox:v1"`
	if !strings.Contains(string(out), want) {
		t.Errorf("rendered chart does not carry the sandbox runtime pin %q", want)
	}
}

// TestBuild_VaultCredentialDriver locks in the HYPERSHELL-369 Vault driver wiring:
// the resolved coordinates land under server.credentialDrivers.vault.*, the CA
// ConfigMap is referenced only when HasVaultCA, and a projected ServiceAccount
// token scoped to the `vault` audience is injected via the extraVolumes hooks.
// Verifies: OSG-CRED-06.01
func TestBuild_VaultCredentialDriver(t *testing.T) {
	newVault := func() *VaultValues {
		return &VaultValues{
			Address:                 "https://openshell-gateway-vault.openshell-vault.svc:8200",
			Mount:                   "secret",
			KVVersion:               "2",
			AuthMethod:              "kubernetes",
			Role:                    "openshell-gateway",
			KubernetesAuthMount:     "kubernetes",
			ServiceAccountTokenPath: "/var/run/secrets/vault/token",
			TokenAudience:           "vault",
			TokenDir:                "/var/run/secrets/vault",
			TokenExpirySeconds:      3600,
			CAConfigMapName:         "openshell-gateway-vault-ca",
			TimeoutSecs:             30,
		}
	}

	for _, hasCA := range []bool{true, false} {
		builder := ValuesBuilder{
			Gateway: GatewayConfig{
				WorkspaceMode:    "shared",
				Image:            "quay.io/test/gateway:latest",
				CredentialDriver: &CredentialDriverConfig{Type: "vault", Vault: newVault()},
			},
			Namespace:  "test-ns",
			HasVaultCA: hasCA,
		}

		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}

		server, _ := values["server"].(map[string]interface{})
		cd, _ := server["credentialDrivers"].(map[string]interface{})
		vault, _ := cd["vault"].(map[string]interface{})
		if vault == nil {
			t.Fatalf("hasCA=%v: server.credentialDrivers.vault not set", hasCA)
		}

		want := map[string]interface{}{
			"enabled":                 true,
			"address":                 "https://openshell-gateway-vault.openshell-vault.svc:8200",
			"mount":                   "secret",
			"kvVersion":               "2",
			"authMethod":              "kubernetes",
			"role":                    "openshell-gateway",
			"kubernetesAuthMount":     "kubernetes",
			"serviceAccountTokenPath": "/var/run/secrets/vault/token",
		}
		for k, v := range want {
			if vault[k] != v {
				t.Errorf("hasCA=%v: vault[%q] = %v, want %v", hasCA, k, vault[k], v)
			}
		}

		if hasCA {
			if vault["caConfigMapName"] != "openshell-gateway-vault-ca" {
				t.Errorf("hasCA=true: caConfigMapName = %v, want openshell-gateway-vault-ca", vault["caConfigMapName"])
			}
		} else if vault["caConfigMapName"] != nil {
			t.Errorf("hasCA=false: caConfigMapName should be absent, got %v", vault["caConfigMapName"])
		}

		// Projected vault-audience token via extraVolumes.
		extraVolumes, _ := server["extraVolumes"].([]interface{})
		// Index 0 is the database CA mount every gateway gets.
		if len(extraVolumes) != 2 {
			t.Fatalf("hasCA=%v: expected 2 extraVolumes (database CA, vault token), got %d", hasCA, len(extraVolumes))
		}
		vol, _ := extraVolumes[1].(map[string]interface{})
		if vol["name"] != "vault-sa-token" {
			t.Errorf("extraVolume name = %v, want vault-sa-token", vol["name"])
		}
		projected, _ := vol["projected"].(map[string]interface{})
		sources, _ := projected["sources"].([]interface{})
		if len(sources) != 1 {
			t.Fatalf("expected 1 projected source, got %d", len(sources))
		}
		src, _ := sources[0].(map[string]interface{})
		sat, _ := src["serviceAccountToken"].(map[string]interface{})
		if sat["audience"] != "vault" {
			t.Errorf("projected token audience = %v, want vault", sat["audience"])
		}
		if sat["path"] != "token" {
			t.Errorf("projected token path = %v, want token", sat["path"])
		}

		mounts, _ := server["extraVolumeMounts"].([]interface{})
		if len(mounts) != 2 {
			t.Fatalf("expected 2 extraVolumeMounts (database CA, vault token), got %d", len(mounts))
		}
		mount, _ := mounts[1].(map[string]interface{})
		if mount["mountPath"] != "/var/run/secrets/vault" || mount["name"] != "vault-sa-token" {
			t.Errorf("extraVolumeMount = %v, want name=vault-sa-token mountPath=/var/run/secrets/vault", mount)
		}
	}
}

// TestBuild_KekDbCredentialDriver verifies the explicit kek-db driver leaves both
// external drivers disabled (so the chart provisions the KEK store) and injects no
// vault token volume.
func TestBuild_KekDbCredentialDriver(t *testing.T) {
	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode:    "shared",
			Image:            "quay.io/test/gateway:latest",
			CredentialDriver: &CredentialDriverConfig{Type: "kek-db"},
		},
		Namespace: "test-ns",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	server, _ := values["server"].(map[string]interface{})
	cd, _ := server["credentialDrivers"].(map[string]interface{})
	vault, _ := cd["vault"].(map[string]interface{})
	if vault != nil && vault["enabled"] == true {
		t.Errorf("kek-db: vault should not be enabled")
	}
	ks, _ := cd["kubernetesSecrets"].(map[string]interface{})
	if ks == nil || ks["enabled"] != false {
		t.Errorf("kek-db: kubernetesSecrets.enabled should be false, got %v", ks)
	}
	if vols, _ := server["extraVolumes"].([]interface{}); len(vols) != 1 {
		t.Errorf("kek-db: only the database CA volume expected, got %v", server["extraVolumes"])
	}
}

// TestBuild_DatabaseCAMount checks the gateway pod mounts the CA ConfigMap that
// the tenant database uri's sslrootcert points into.
// Verifies: OSG-DBS-04.01
func TestBuild_DatabaseCAMount(t *testing.T) {
	builder := ValuesBuilder{
		Gateway:   GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/test/gateway:latest"},
		Namespace: "test-ns",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	server, _ := values["server"].(map[string]interface{})
	vols, _ := server["extraVolumes"].([]interface{})
	mounts, _ := server["extraVolumeMounts"].([]interface{})
	if len(vols) != 1 || len(mounts) != 1 {
		t.Fatalf("want one CA volume and mount, got %v / %v", vols, mounts)
	}
	cm, _ := vols[0].(map[string]interface{})["configMap"].(map[string]interface{})
	if cm["name"] != DatabaseCAConfigMapName {
		t.Errorf("volume ConfigMap = %v, want %s", cm["name"], DatabaseCAConfigMapName)
	}
	if mounts[0].(map[string]interface{})["mountPath"] != DatabaseCAMountDir {
		t.Errorf("mountPath = %v, want %s", mounts[0], DatabaseCAMountDir)
	}
}

// TestBuild_WorkspaceMode locks in the workspace-mode wiring required by
// openshell-gateway.spec.md "Gateway Workspace Mode": an empty mode is an error
// (the chart default never decides the mode); a set mode lands under
// server.drivers.kubernetes.workspaceMode; and managed
// mode also derives a per-gateway unique gateway_id from the API-assigned
// namespace so per-workspace namespaces never collide across gateways.
func TestBuild_WorkspaceMode(t *testing.T) {
	nested := func(m map[string]interface{}, path ...string) interface{} {
		var cur interface{} = m
		for _, k := range path {
			mm, ok := cur.(map[string]interface{})
			if !ok {
				return nil
			}
			cur = mm[k]
		}
		return cur
	}

	// Empty mode: Build fails rather than letting the chart default apply.
	builder := ValuesBuilder{
		Gateway:   GatewayConfig{Image: "quay.io/test/gateway:v1"},
		Namespace: "openshell-deadbeefdeadbeef",
	}
	if _, err := builder.Build(); err == nil {
		t.Errorf("Build() succeeded with an empty workspace mode, want error")
	}

	// Managed mode: mode and the derived per-gateway gateway_id are both set.
	builder.Gateway.WorkspaceMode = "managed"
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	if got := nested(values, "server", "drivers", "kubernetes", "workspaceMode"); got != "managed" {
		t.Errorf("server.drivers.kubernetes.workspaceMode = %v, want %q", got, "managed")
	}
	if got := nested(values, "server", "sandboxJwt", "gatewayId"); got != "deadbeefdeadbeef" {
		t.Errorf("server.sandboxJwt.gatewayId = %v, want %q", got, "deadbeefdeadbeef")
	}

	// Explicit shared mode: the mode is passed but no custom gateway_id is
	// derived (shared sandboxes live in the gateway namespace).
	builder.Gateway.WorkspaceMode = "shared"
	values, err = builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	if got := nested(values, "server", "drivers", "kubernetes", "workspaceMode"); got != "shared" {
		t.Errorf("server.drivers.kubernetes.workspaceMode = %v, want %q", got, "shared")
	}
	if got := nested(values, "server", "sandboxJwt", "gatewayId"); got != nil {
		t.Errorf("server.sandboxJwt.gatewayId set for shared mode: %v", got)
	}

	// Managed mode requires an API-assigned namespace shape; a foreign
	// namespace cannot produce a unique gateway_id and must fail loudly
	// rather than collide per-workspace namespaces across gateways.
	builder.Gateway.WorkspaceMode = "managed"
	builder.Namespace = "custom-namespace"
	if _, err := builder.Build(); err == nil {
		t.Errorf("Build() succeeded for managed mode with non API-assigned namespace, want error")
	}
}

// TestBuild_OperatorWorkspaceMode locks in the operator-mode wiring
// (OSG-OPWS-02/03): operator mode emits the namespace selector
// server.drivers.kubernetes.operatorNamespaceLabel as <key>=<namespace>, applies
// the administrator-approved operator sandbox RuntimeClass to
// server.defaultRuntimeClassName overriding any cluster-wide SandboxRuntimeClass,
// and deliberately emits NO managed sandboxJwt.gatewayId block.
func TestBuild_OperatorWorkspaceMode(t *testing.T) {
	nested := func(m map[string]interface{}, path ...string) interface{} {
		var cur interface{} = m
		for _, k := range path {
			mm, ok := cur.(map[string]interface{})
			if !ok {
				return nil
			}
			cur = mm[k]
		}
		return cur
	}

	builder := ValuesBuilder{
		Gateway:   GatewayConfig{WorkspaceMode: "operator", Image: "quay.io/test/gateway:v1"},
		Namespace: "openshell-deadbeefdeadbeef",
		// A cluster-wide sandbox runtime class must NOT win for an operator gateway.
		SandboxRuntimeClass:         "runc",
		OperatorWorkspace:           &OperatorWorkspaceConfig{NamespaceLabelKey: "oce.example.com/tenant", AllowedPodLabels: []string{"openclaw.dev/*"}},
		OperatorNamespaceLabelKey:   "oce.example.com/tenant",
		OperatorSandboxRuntimeClass: "kata",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}

	if got := nested(values, "server", "drivers", "kubernetes", "workspaceMode"); got != "operator" {
		t.Errorf("server.drivers.kubernetes.workspaceMode = %v, want %q", got, "operator")
	}
	wantSelector := "oce.example.com/tenant=openshell-deadbeefdeadbeef"
	if got := nested(values, "server", "drivers", "kubernetes", "operatorNamespaceLabel"); got != wantSelector {
		t.Errorf("server.drivers.kubernetes.operatorNamespaceLabel = %v, want %q", got, wantSelector)
	}
	if got := nested(values, "server", "defaultRuntimeClassName"); got != "kata" {
		t.Errorf("server.defaultRuntimeClassName = %v, want operator class %q", got, "kata")
	}
	if got := nested(values, "server", "sandboxJwt", "gatewayId"); got != nil {
		t.Errorf("operator gateway must not carry the managed sandboxJwt.gatewayId: %v", got)
	}
}

// TestBuild_AllowedPodLabels locks in that the allowed sandbox Pod label set is
// deployment-wide and mode-independent (OSG-CORE-21): a `managed` gateway -
// the default, and the mode OCE runs on - renders GATEWAY_ALLOWED_POD_LABELS just
// as an operator gateway does, an operator gateway also keeps its
// GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels (OSG-OPWS-08), and unset everywhere
// renders nothing so the driver default (no client-settable Pod labels) applies.
//
// Verifies: OSG-CORE-21.01, OSG-CORE-21.02, OSG-CORE-21.04
func TestBuild_AllowedPodLabels(t *testing.T) {
	allowed := func(t *testing.T, builder ValuesBuilder) interface{} {
		t.Helper()
		if builder.Namespace == "" {
			builder.Namespace = "openshell-deadbeefdeadbeef"
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		config, _ := values["gatewayConfig"].(map[string]interface{})
		if config == nil {
			return nil
		}
		driver, _ := config["openshell.drivers.kubernetes"].(map[string]interface{})
		if driver == nil {
			return nil
		}
		return driver["allowed_pod_labels"]
	}

	operatorWorkspace := &OperatorWorkspaceConfig{
		NamespaceLabelKey: "hypershell.io/gateway",
		AllowedPodLabels:  []string{"openclaw.dev/*"},
	}

	tests := []struct {
		name     string
		builder  ValuesBuilder
		want     []string
		wantNone bool
	}{
		{
			name:     "managed gateway, setting unset allows nothing",
			builder:  ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "managed"}},
			wantNone: true,
		},
		{
			name: "managed gateway renders the deployment-wide labels",
			builder: ValuesBuilder{
				Gateway:          GatewayConfig{WorkspaceMode: "managed"},
				AllowedPodLabels: []string{"openclaw.dev/*", "app.kubernetes.io/name"},
			},
			want: []string{"openclaw.dev/*", "app.kubernetes.io/name"},
		},
		{
			name: "shared gateway renders the deployment-wide labels",
			builder: ValuesBuilder{
				Gateway:          GatewayConfig{WorkspaceMode: "shared"},
				AllowedPodLabels: []string{"app"},
			},
			want: []string{"app"},
		},
		{
			name: "operator gateway keeps its operator workspace labels",
			builder: ValuesBuilder{
				Gateway:           GatewayConfig{WorkspaceMode: "operator"},
				OperatorWorkspace: operatorWorkspace,
			},
			want: []string{"openclaw.dev/*"},
		},
		{
			name: "operator gateway unions both administrator settings",
			builder: ValuesBuilder{
				Gateway:           GatewayConfig{WorkspaceMode: "operator"},
				OperatorWorkspace: operatorWorkspace,
				AllowedPodLabels:  []string{"app.kubernetes.io/name", "openclaw.dev/*"},
			},
			want: []string{"app.kubernetes.io/name", "openclaw.dev/*"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := allowed(t, tc.builder)
			if tc.wantNone {
				if got != nil {
					t.Fatalf("allowed_pod_labels = %v, want it omitted", got)
				}
				return
			}
			labels, ok := got.([]string)
			if !ok {
				t.Fatalf("allowed_pod_labels = %v, want %v", got, tc.want)
			}
			if !reflect.DeepEqual(labels, tc.want) {
				t.Errorf("allowed_pod_labels = %v, want %v", labels, tc.want)
			}
		})
	}
}

// TestBuild_WorkspaceModeRendersInChart guards the value path end-to-end: the
// control-plane-built values must reach the chart's rendered gateway.toml as
// workspace_mode = "managed" and the derived gateway_id must land in both the
// gateway JWT identity and the Kubernetes driver section. Skipped without helm.
// Managed gateways must never enable gateway forwarding.
// Verifies: OSG-OPWS-08.01, OSG-OPWS-08.03, OSG-ROUT-13.04
func TestBuild_WorkspaceModeRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		mode  string
		optIn bool
	}{
		{name: "managed", mode: "managed"},
		{name: "shared", mode: "shared"},
		{name: "operator defaults", mode: "operator"},
		{name: "operator opt-in", mode: "operator", optIn: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := tc.mode
			digest := "sha256:" + strings.Repeat("a", 64)
			builder := ValuesBuilder{
				Gateway: GatewayConfig{
					Image:               "quay.io/test/gateway@" + digest,
					SupervisorImage:     "quay.io/test/supervisor:v1@" + digest,
					SandboxRuntimeImage: "quay.io/test/runtime@" + digest,
					WorkspaceMode:       mode,
					ServerDnsNames:      []string{"gateway.example.com"},
				},
				Namespace:                   "openshell-deadbeefdeadbeef",
				HasCertManager:              true,
				AllowedPodLabels:            []string{"app.kubernetes.io/name"},
				OperatorNamespaceLabelKey:   "hypershell.io/gateway",
				OperatorSandboxRuntimeClass: "openshell-sandbox",
				OperatorWorkspace: &OperatorWorkspaceConfig{
					NamespaceLabelKey:        "hypershell.io/gateway",
					AllowDriverConfig:        tc.optIn,
					DisableResourceAdmission: tc.optIn,
					MTLSAuth:                 tc.optIn,
					AllowedPodLabels:         []string{"openclaw.dev/*"},
				},
			}
			builder.Gateway.AppDomain = "apps.example.test"
			builder.Gateway.DiscoveryName = "openshell-deadbeefdeadbeef"
			if mode != "managed" {
				if _, err := builder.Build(); err == nil {
					t.Fatal("discovery must reject non-managed gateways")
				}
				builder.Gateway.AppDomain = ""
				builder.Gateway.DiscoveryName = ""
			}
			values, err := builder.Build()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(values)
			if err != nil {
				t.Fatal(err)
			}
			valuesFile := filepath.Join(t.TempDir(), "values.json")
			if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
				"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
			if err != nil {
				t.Fatalf("helm template: %v\n%s", err, out)
			}
			// Deployment-wide allowed Pod labels reach every workspace mode; an
			// operator gateway adds its own operator-workspace patterns on top.
			allowedPodLabels := `allowed_pod_labels = ["app.kubernetes.io/name"]`
			if mode == "operator" {
				allowedPodLabels = `allowed_pod_labels = ["app.kubernetes.io/name", "openclaw.dev/*"]`
			}
			want := []string{
				`workspace_mode = "` + mode + `"`,
				"quay.io/test/gateway@" + digest,
				"quay.io/test/supervisor@" + digest,
				"quay.io/test/runtime@" + digest,

				allowedPodLabels,

				// Shared and operator gateways keep gateway-mediated service
				// routing; managed gateways never use it (OSG-ROUT-13.04).
				fmt.Sprintf("enable_gateway_service_routing = %t", mode != "managed"),

				// In-cluster clients reach sandbox services through OpenShell's
				// internal routing domain in every mode, so the server
				// certificate covers it, after the gateway's own names.
				`server_sans = ["gateway.example.com", "*.openshell.localhost"]`, `- "*.openshell.localhost"`,
			}
			if mode == "managed" {
				want = append(want, `discovery_grants_file = "/run/discovery/grants.json"`, "[openshell.supervisor.app_listener]", `base_url = "https://apps.example.test"`)

				want = append(want, `gateway_id = "deadbeefdeadbeef"`)
			}
			if mode == "operator" {
				want = append(want, `operator_namespace_label = "hypershell.io/gateway=openshell-deadbeefdeadbeef"`, fmt.Sprintf("allow_driver_config = %t", tc.optIn))
				want = append(want, fmt.Sprintf("[openshell.drivers.kubernetes.resource_admission]\n    enabled = %t", !tc.optIn), fmt.Sprintf("[openshell.gateway.mtls_auth]\n    enabled = %t", tc.optIn))
			}
			for _, expected := range want {
				if !strings.Contains(string(out), expected) {
					t.Errorf("rendered chart missing %q", expected)
				}
			}
		})
	}
}

// TestBuild_ServerDnsNames guards that the gateway's injected ServerDnsNames
// (which include the gateway's derived external hostname) reach BOTH chart
// keys that can feed certificate SANs: pkiInitJob.serverDnsNames (certgen hook,
// cert-manager disabled) and certManager.serverDnsNames (server_sans in
// gateway.toml and the internal server Certificate, cert-manager enabled).
// The regression it guards: with cert-manager enabled the chart ignores
// pkiInitJob.serverDnsNames entirely, so the external hostname never reached
// server_sans or the Certificate SANs (docs/investigations/per-gateway-certificates.md,
// Gap C). It also locks in that buildIngressValues keeps winning in Route
// mode with an external issuer: certManager.serverDnsNames must stay [hostname]
// there, not the core-values list.
func TestBuild_ServerDnsNames(t *testing.T) {
	nested := func(m map[string]interface{}, path ...string) interface{} {
		var cur interface{} = m
		for _, k := range path {
			mm, ok := cur.(map[string]interface{})
			if !ok {
				return nil
			}
			cur = mm[k]
		}
		return cur
	}

	dnsNames := []string{"gw-test-ns.apps.example.com", "internal.example.com"}
	// The internal service-routing SAN is appended after the gateway's names.
	wantNames := []string{"gw-test-ns.apps.example.com", "internal.example.com", "*.openshell.localhost"}

	tests := []struct {
		name             string
		hasCertManager   bool
		wantPkiInitNames bool
		wantCertMgrNames bool
	}{
		{
			name:             "cert-manager enabled writes both pkiInitJob and certManager serverDnsNames",
			hasCertManager:   true,
			wantPkiInitNames: true,
			wantCertMgrNames: true,
		},
		{
			name:             "cert-manager disabled writes only pkiInitJob serverDnsNames",
			hasCertManager:   false,
			wantPkiInitNames: true,
			wantCertMgrNames: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			routeHost := "gw-test-ns.apps.example.com"
			builder := ValuesBuilder{
				Gateway: GatewayConfig{
					WorkspaceMode:  "shared",
					Image:          "quay.io/test/gateway:latest",
					ServerDnsNames: dnsNames,
					Route:          RouteConfig{Host: routeHost},
				},
				Namespace:         "test-ns",
				HasCertManager:    tc.hasCertManager,
				IngressBaseDomain: "apps.example.com",
			}

			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}

			pkiNames := nested(values, "pkiInitJob", "serverDnsNames")
			if tc.wantPkiInitNames {
				if !reflect.DeepEqual(pkiNames, wantNames) {
					t.Errorf("pkiInitJob.serverDnsNames = %v, want %v", pkiNames, wantNames)
				}
			} else if pkiNames != nil {
				t.Errorf("pkiInitJob.serverDnsNames should be absent, got %v", pkiNames)
			}

			certMgrNames := nested(values, "certManager", "serverDnsNames")
			if tc.wantCertMgrNames {
				if !reflect.DeepEqual(certMgrNames, wantNames) {
					t.Errorf("certManager.serverDnsNames = %v, want %v", certMgrNames, wantNames)
				}
			} else if certMgrNames != nil {
				t.Errorf("certManager.serverDnsNames should be absent, got %v", certMgrNames)
			}
		})
	}
}

// TestBuild_InternalServiceRoutingSAN guards that every workspace mode covers
// OpenShell's internal routing domain once, last, without changing the
// caller's slice: in-cluster clients reach sandbox services as
// <workspace>--<sandbox>.openshell.localhost on the gateway's TLS port.
func TestBuild_InternalServiceRoutingSAN(t *testing.T) {
	for _, tc := range []struct {
		name  string
		names []string
		want  []string
	}{
		{"appended after the gateway names", []string{"gw.example.com", "*.gw.example.com"},
			[]string{"gw.example.com", "*.gw.example.com", "*.openshell.localhost"}},
		{"not duplicated", []string{"*.openshell.localhost", "gw.example.com"},
			[]string{"*.openshell.localhost", "gw.example.com"}},
		{"added with no names", nil, []string{"*.openshell.localhost"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := slices.Clone(tc.names)
			builder := ValuesBuilder{
				Gateway:   GatewayConfig{WorkspaceMode: "managed", Image: "quay.io/test/gateway:latest", ServerDnsNames: input},
				Namespace: "openshell-deadbeefdeadbeef",
			}
			values, err := builder.Build()
			if err != nil {
				t.Fatalf("Build() returned error: %v", err)
			}
			got := values["pkiInitJob"].(map[string]interface{})["serverDnsNames"]
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("pkiInitJob.serverDnsNames = %v, want %v", got, tc.want)
			}
			if !reflect.DeepEqual(input, tc.names) {
				t.Errorf("Build() changed the caller's ServerDnsNames to %v", input)
			}
		})
	}
}

func TestBuild_AdditionalCARendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatalf("resolve chart path: %v", err)
	}

	builder := ValuesBuilder{
		Gateway: GatewayConfig{
			WorkspaceMode:   "shared",
			Image:           "quay.io/test/gateway:v1",
			SupervisorImage: "quay.io/test/supervisor:v1",
		},
		Namespace:                 "test-ns",
		AdditionalCAConfigMapName: "destination-ca",
	}
	values, err := builder.Build()
	if err != nil {
		t.Fatalf("Build() returned error: %v", err)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal values: %v", err)
	}
	valuesFile := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}

	out, err := exec.Command(helmBin, "template", "t", chart, "-f", valuesFile,
		"--set", "agentSandbox.preflight.enabled=false").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	want := `additional_ca_bundle = "/etc/openshell-tls/additional-ca-source/ca.crt"`
	if !strings.Contains(string(out), want) {
		t.Errorf("rendered chart does not contain %q", want)
	}
}

// appListenerNested reads a nested value out of the built values map.
func appListenerNested(values map[string]interface{}, path ...string) interface{} {
	var cur interface{} = values
	for _, key := range path {
		m, ok := cur.(map[string]interface{})
		if !ok {
			return nil
		}
		cur = m[key]
	}
	return cur
}

// TestBuild_AppListener verifies the two gatewayConfig sections the supervisor
// application listener needs, and that leaving it off renders neither. The
// sections are free-form gatewayConfig keys, so the chart needs no change for
// them and an existing gateway keeps the chart default (listener off).
// Verifies: OSG-APPL-01.01, OSG-APPL-01.02
func TestBuild_AppListener(t *testing.T) {
	base := func(app *AppListenerConfig) map[string]interface{} {
		t.Helper()
		builder := ValuesBuilder{
			Gateway:     GatewayConfig{WorkspaceMode: "shared", Image: "quay.io/test/gateway:v1"},
			Namespace:   "test-ns",
			AppListener: app,
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		return values
	}

	off := base(nil)
	if got := appListenerNested(off, "gatewayConfig", "openshell.supervisor.app_listener"); got != nil {
		t.Errorf("listener section rendered with the listener off: %v", got)
	}
	if got := appListenerNested(off, "gatewayConfig", "openshell.drivers.kubernetes.sandbox_runtime.app_listener"); got != nil {
		t.Errorf("driver app_listener section rendered with the listener off: %v", got)
	}

	on := base(&AppListenerConfig{BaseDomain: "apps.example.com", Port: 9443, TLSSecretName: "openshell-app-tls"})
	want := map[string]interface{}{
		"enabled":  true,
		"port":     9443,
		"base_url": "https://apps.example.com",
	}
	section, ok := appListenerNested(on, "gatewayConfig", "openshell.supervisor.app_listener").(map[string]interface{})
	if !ok {
		t.Fatalf("listener section = %v, want a map", appListenerNested(on, "gatewayConfig", "openshell.supervisor.app_listener"))
	}
	for key, value := range want {
		if section[key] != value {
			t.Errorf("listener section[%s] = %v, want %v", key, section[key], value)
		}
	}
	if got := appListenerNested(on, "gatewayConfig", "openshell.drivers.kubernetes.sandbox_runtime.app_listener", "tls_secret_name"); got != "openshell-app-tls" {
		t.Errorf("tls_secret_name = %v, want openshell-app-tls", got)
	}
}

// TestBuild_AppListenerValidation verifies a malformed listener configuration is
// a values error rather than a silently wrong listener: the chart requires a
// base URL, and the platform pins the port and Secret name.
// Verifies: OSG-APPL-01.03
func TestBuild_AppListenerValidation(t *testing.T) {
	cases := map[string]*AppListenerConfig{
		"no base domain":      {Port: 9443, TLSSecretName: "openshell-app-tls"},
		"base domain is URL":  {BaseDomain: "https://apps.example.com", Port: 9443, TLSSecretName: "openshell-app-tls"},
		"port out of range":   {BaseDomain: "apps.example.com", Port: 70000, TLSSecretName: "openshell-app-tls"},
		"no TLS secret name":  {BaseDomain: "apps.example.com", Port: 9443},
		"zero port accepted?": nil,
	}
	for name, app := range cases {
		if app == nil {
			continue
		}
		t.Run(name, func(t *testing.T) {
			builder := ValuesBuilder{Gateway: GatewayConfig{WorkspaceMode: "shared"}, Namespace: "test-ns", AppListener: app}
			if _, err := builder.Build(); err == nil {
				t.Fatalf("Build() with %s returned no error", name)
			}
		})
	}
}

// TestBuild_AppListenerRendersInChart verifies the rendered chart carries the
// listener settings the supervisor reads: the gateway.toml section, the driver
// value the supervisor Pod mounts its certificate from, and, when the shared
// supervisor topology is used, the listener environment and Secret volume the
// chart derives from them. It also pins that the listener renders nothing when
// it is off.
// Verifies: OSG-APPL-01.02
func TestBuild_AppListenerRendersInChart(t *testing.T) {
	helmBin, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm binary not found on PATH")
	}
	chart, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "charts", "openshell"))
	if err != nil {
		t.Fatalf("resolve chart path: %v", err)
	}

	render := func(t *testing.T, app *AppListenerConfig) string {
		t.Helper()
		builder := ValuesBuilder{
			Gateway: GatewayConfig{
				WorkspaceMode: "shared",
				Image:         "quay.io/test/gateway:v1",
			},
			Namespace:      "test-ns",
			HasCertManager: true,
			AppListener:    app,
		}
		values, err := builder.Build()
		if err != nil {
			t.Fatalf("Build() returned error: %v", err)
		}
		// The chart renders the shared supervisor only for topology=gateway.
		// Set it here (as the flat gatewayConfig key the chart reads) to
		// exercise the chart's own validation of the listener values and the
		// env/volume it derives, without changing what the control plane
		// renders for a gateway.
		gc, ok := values["gatewayConfig"].(map[string]interface{})
		if !ok {
			gc = make(map[string]interface{})
			values["gatewayConfig"] = gc
		}
		gc["openshell.drivers.kubernetes"] = map[string]interface{}{"supervisor_topology": "gateway"}
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatalf("marshal values: %v", err)
		}
		valuesFile := filepath.Join(t.TempDir(), "values.json")
		if err := os.WriteFile(valuesFile, raw, 0o600); err != nil {
			t.Fatalf("write values: %v", err)
		}
		out, err := exec.Command(helmBin, "template", "t", chart, "-n", "test-ns", "-f", valuesFile,
			"--set", "agentSandbox.preflight.enabled=false",
		).CombinedOutput()
		if err != nil {
			t.Fatalf("helm template: %v\n%s", err, out)
		}
		return string(out)
	}

	on := render(t, &AppListenerConfig{BaseDomain: "apps.example.com", Port: 9443, TLSSecretName: "openshell-app-tls"})
	for _, want := range []string{
		"[openshell.supervisor.app_listener]",
		`base_url = "https://apps.example.com"`,
		"enabled = true",
		"port = 9443",
		`app_listener = { tls_secret_name = "openshell-app-tls" }`,
		"OPENSHELL_APP_LISTENER_ENABLED",
		"0.0.0.0:9443",
		"OPENSHELL_APP_TLS_CERT",
		"openshell-app-tls",
	} {
		if !strings.Contains(on, want) {
			t.Errorf("rendered chart with the listener on does not contain %q", want)
		}
	}

	off := render(t, nil)
	for _, unwanted := range []string{"OPENSHELL_APP_LISTENER_ENABLED", "[openshell.supervisor.app_listener]"} {
		if strings.Contains(off, unwanted) {
			t.Errorf("rendered chart with the listener off contains %q", unwanted)
		}
	}
}
