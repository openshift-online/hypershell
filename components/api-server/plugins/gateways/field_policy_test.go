package gateways

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// TestGatewayFieldCensus enforces the default-deny guarantee (PLAT-DATA-23.07): every
// field on the Gateway model must be explicitly classified as user-writable or
// control-plane-only. A new field added without a decision FAILS this test, so the
// ownership rule is enforced in CI rather than by review alone.
func TestGatewayFieldCensus(t *testing.T) {
	gwType := reflect.TypeOf(Gateway{})
	for i := 0; i < gwType.NumField(); i++ {
		field := gwType.Field(i)
		// Embedded framework metadata (api.Meta, TraceMeta) is server-owned wholesale:
		// ids, timestamps, and trace context are never caller-authored.
		if field.Anonymous {
			continue
		}
		tag := field.Tag.Get("json")
		name := strings.Split(tag, ",")[0]
		if name == "" || name == "-" {
			t.Fatalf("Gateway field %q has no json tag; classify it in gatewayFieldOwnership", field.Name)
		}
		if _, ok := gatewayFieldOwnership[name]; !ok {
			t.Fatalf("Gateway field %q (json %q) is not classified in gatewayFieldOwnership; "+
				"a new gateway field is control-plane-only by default and must be declared "+
				"there (PLAT-DATA-23.07)", field.Name, name)
		}
	}
}

func TestEnforceGatewayFieldPolicyCreate(t *testing.T) {
	img := "quay.io/example/image:v1"
	oidc := `{"issuer":"https://kc"}`

	tests := []struct {
		name      string
		kind      rbac.GatewayWriterKind
		gateway   *Gateway
		wantField string // "" means accepted
	}{
		{"user with only name+cluster accepted", rbac.GatewayWriterUser, &Gateway{Name: "gw", ClusterId: "c1"}, ""},
		{"user requesting dedicated_route is accepted by the field policy", rbac.GatewayWriterUser, &Gateway{Name: "gw", DedicatedRoute: boolPtr(true)}, ""},
		{"import requesting dedicated_route passes the field policy (the funnel rejects it)", rbac.GatewayWriterImport, &Gateway{Name: "gw", DedicatedRoute: boolPtr(true)}, ""},
		{"user with image rejected", rbac.GatewayWriterUser, &Gateway{Name: "gw", Image: &img}, "image"},
		{"import with oidc rejected", rbac.GatewayWriterImport, &Gateway{Name: "gw", Oidc: &oidc}, "oidc"},
		{"control-plane with image accepted", rbac.GatewayWriterControlPlane, &Gateway{Name: "gw", Image: &img}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := enforceGatewayFieldPolicyCreate(tc.kind, tc.gateway)
			assertFieldPolicy(t, err, tc.wantField)
		})
	}
}

func TestEnforceGatewayFieldPolicyUpdate(t *testing.T) {
	imgA, imgB := "img:a", "img:b"
	stored := &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA}
	commit := strings.Repeat("c2", 20)
	sourcePath := ".hypershell/base/gateways/gw.yaml"
	optedIn := &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, DedicatedRoute: boolPtr(true)}

	tests := []struct {
		name      string
		kind      rbac.GatewayWriterKind
		stored    *Gateway // nil means the shared stored gateway (no dedicated_route)
		incoming  *Gateway
		wantField string
	}{
		{"user rename accepted", rbac.GatewayWriterUser, nil, &Gateway{Name: "renamed", ClusterId: "c1", Image: &imgA}, ""},
		{"user resend unchanged image is no-op", rbac.GatewayWriterUser, nil, &Gateway{Name: "renamed", ClusterId: "c1", Image: &imgA}, ""},
		{"user changing image rejected", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgB}, "image"},
		{"user changing cluster_id rejected", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c2", Image: &imgA}, "cluster_id"},
		{"user adding dedicated_route rejected", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, DedicatedRoute: boolPtr(true)}, "dedicated_route"},
		{"user explicit false is not a request", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, DedicatedRoute: boolPtr(false)}, ""},
		{"user resend unchanged dedicated_route is no-op", rbac.GatewayWriterUser, optedIn, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, DedicatedRoute: boolPtr(true)}, ""},
		{"user removing dedicated_route rejected", rbac.GatewayWriterUser, optedIn, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, DedicatedRoute: boolPtr(false)}, "dedicated_route"},
		{"user dropping dedicated_route rejected", rbac.GatewayWriterUser, optedIn, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA}, "dedicated_route"},
		{"user setting status rejected", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, Status: strPtr("Healthy")}, "status"},
		{"import changing image rejected", rbac.GatewayWriterImport, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgB}, "image"},
		{"import adding dedicated_route rejected", rbac.GatewayWriterImport, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, DedicatedRoute: boolPtr(true)}, "dedicated_route"},
		{"control-plane changing image accepted", rbac.GatewayWriterControlPlane, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgB}, ""},
		// source_commit_sha is server-owned and set by the handler from the import
		// metadata; the field policy never rejects it (PLAT-DATA-11.08).
		{"import changing only source_commit_sha accepted", rbac.GatewayWriterImport, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, SourceCommitSha: &commit}, ""},
		{"user write with a server-set source_commit_sha accepted", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, SourceCommitSha: &commit}, ""},
		// source_path is server-owned and set by the handler from an import
		// request; the field policy never rejects it (PLAT-DATA-11.09).
		{"import changing only source_path accepted", rbac.GatewayWriterImport, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, SourcePath: &sourcePath}, ""},
		{"user write with a server-set source_path accepted", rbac.GatewayWriterUser, nil, &Gateway{Name: "gw", ClusterId: "c1", Image: &imgA, SourcePath: &sourcePath}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			current := tc.stored
			if current == nil {
				current = stored
			}
			err := enforceGatewayFieldPolicyUpdate(context.Background(), tc.kind, current, tc.incoming)
			assertFieldPolicy(t, err, tc.wantField)
		})
	}
}

func assertFieldPolicy(t *testing.T, err *errors.ServiceError, wantField string) {
	t.Helper()
	if wantField == "" {
		if err != nil {
			t.Fatalf("expected the write to be accepted, got %v", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("expected rejection naming %q, got nil", wantField)
	}
	if !strings.Contains(err.Error(), wantField) {
		t.Fatalf("expected the rejection to name %q, got %q", wantField, err.Error())
	}
}

// target_bundle is checked before the control-plane bypass: only a request
// marked as a platform:admin caller may change it, for every writer class.
// Verifies: SEC-RBAC-36.01, SEC-RBAC-36.02, PLAT-DATA-33.07
func TestFieldPolicyTargetBundleNeedsPlatformAdmin(t *testing.T) {
	b1, b2 := "b1", "b2"
	stored := &Gateway{Name: "gw", ClusterId: "c1", TargetBundle: &b1}
	changed := &Gateway{Name: "gw", ClusterId: "c1", TargetBundle: &b2}
	for _, kind := range []rbac.GatewayWriterKind{rbac.GatewayWriterUser, rbac.GatewayWriterImport, rbac.GatewayWriterControlPlane} {
		err := enforceGatewayFieldPolicyUpdate(context.Background(), kind, stored, changed)
		assertFieldPolicy(t, err, "target_bundle")
		if err := enforceGatewayFieldPolicyUpdate(context.Background(), kind, stored, stored); err != nil {
			t.Fatalf("%s resend of stored target_bundle rejected: %v", kind, err)
		}
	}
	if err := enforceGatewayFieldPolicyUpdate(withTargetBundleWriter(context.Background()), rbac.GatewayWriterUser, stored, changed); err != nil {
		t.Fatalf("platform:admin target_bundle change rejected: %v", err)
	}
}

// enable_sandbox_updates is checked before the control-plane bypass, exactly
// like target_bundle: only a request marked as a platform:admin caller may
// change it, for every writer class.
// Verifies: SEC-RBAC-36.04, SEC-RBAC-36.05, PLAT-DATA-48.05
func TestFieldPolicyEnableSandboxUpdatesNeedsPlatformAdmin(t *testing.T) {
	off, on := false, true
	stored := &Gateway{Name: "gw", ClusterId: "c1", EnableSandboxUpdates: &off}
	changed := &Gateway{Name: "gw", ClusterId: "c1", EnableSandboxUpdates: &on}
	for _, kind := range []rbac.GatewayWriterKind{rbac.GatewayWriterUser, rbac.GatewayWriterImport, rbac.GatewayWriterControlPlane} {
		err := enforceGatewayFieldPolicyUpdate(context.Background(), kind, stored, changed)
		assertFieldPolicy(t, err, "enable_sandbox_updates")
		if err := enforceGatewayFieldPolicyUpdate(context.Background(), kind, stored, stored); err != nil {
			t.Fatalf("%s resend of stored enable_sandbox_updates rejected: %v", kind, err)
		}
	}
	if err := enforceGatewayFieldPolicyUpdate(withEnableSandboxUpdatesWriter(context.Background()), rbac.GatewayWriterUser, stored, changed); err != nil {
		t.Fatalf("platform:admin enable_sandbox_updates change rejected: %v", err)
	}
}
