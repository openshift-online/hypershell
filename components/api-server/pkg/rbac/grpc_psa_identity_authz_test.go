package rbac

import (
	"context"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

func psaIdentityMethods() []struct {
	method string
	req    interface{}
} {
	svc := func(name string) string { return "/hypershell.v1.PlatformServiceAccountIdentityService/" + name }
	return []struct {
		method string
		req    interface{}
	}{
		{svc("ListImportedPlatformServiceAccounts"), &pb.ListImportedPlatformServiceAccountsRequest{}},
		{svc("WatchImportedPlatformServiceAccounts"), &pb.WatchImportedPlatformServiceAccountsRequest{}},
		{svc("ReportPlatformServiceAccountIdentity"), &pb.ReportPlatformServiceAccountIdentityRequest{Id: "psa-1"}},
	}
}

// A user caller, a platform:admin included, gets PermissionDenied from every
// method of the identity reconciler service.
// Verifies: PLAT-PSA-29, SEC-RBAC-09
func TestAuthorizeUserGRPC_PlatformServiceAccountIdentityDenied(t *testing.T) {
	for _, m := range psaIdentityMethods() {
		for _, bindings := range [][]BindingSummary{{adminBinding}, {creatorBinding}, nil} {
			if got := status.Code(authorizeUserGRPC(m.method, m.req, bindings)); got != codes.PermissionDenied {
				t.Fatalf("authorizeUserGRPC(%s, %v) = %s, want PermissionDenied", m.method, bindings, got)
			}
		}
	}
}

// A registered control plane is authorized on the three methods without
// Repository metadata, and denied on any other method of the service.
// Verifies: PLAT-PSA-29, SEC-RBAC-09
func TestAuthorizeControlPlaneGRPC_PlatformServiceAccountIdentity(t *testing.T) {
	for _, m := range psaIdentityMethods() {
		if err := authorizeControlPlaneGRPC(context.Background(), "cluster-1", m.method, m.req, nil, nil); err != nil {
			t.Fatalf("%s by a registered control plane = %v, want nil", m.method, err)
		}
	}
	unknown := "/hypershell.v1.PlatformServiceAccountIdentityService/DeleteImportedPlatformServiceAccount"
	if got := status.Code(authorizeControlPlaneGRPC(context.Background(), "cluster-1", unknown, nil, nil, nil)); got != codes.PermissionDenied {
		t.Fatalf("%s = %s, want PermissionDenied", unknown, got)
	}
}

// A bootstrap-allowlisted account that is not a registered control plane, and
// a platform:admin user, are denied on every method through the interceptor.
// Verifies: PLAT-PSA-29, SEC-RBAC-09
func TestUnaryInterceptor_PlatformServiceAccountIdentityDenied(t *testing.T) {
	const sa = "service-account-hypershell-control-plane"
	interceptor := RBACUnaryInterceptor(fakeLookup{bindings: []BindingSummary{adminBinding}}, fakeProvisioner{userID: "user-1"}, nil, nil, nil, nil, nil, AuthzConfig{EnforceRBAC: true, ServiceAccounts: []string{sa}})
	for _, m := range psaIdentityMethods() {
		for _, username := range []string{sa, "platform-admin"} {
			ctx := auth.SetUsernameContext(context.Background(), username)
			_, err := interceptor(ctx, m.req, &grpc.UnaryServerInfo{FullMethod: m.method},
				func(context.Context, interface{}) (interface{}, error) { return nil, nil })
			if got := status.Code(err); got != codes.PermissionDenied {
				t.Fatalf("%s by %s = %s, want PermissionDenied", m.method, username, got)
			}
		}
	}
}

// Verifies: PLAT-PSA-29
func TestIsControlPlaneOnlyMethod(t *testing.T) {
	for _, m := range psaIdentityMethods() {
		if !IsControlPlaneOnlyMethod(m.method) {
			t.Fatalf("IsControlPlaneOnlyMethod(%s) = false, want true", m.method)
		}
	}
	for _, method := range []string{
		"/hypershell.v1.PlatformServiceAccountService/ListPlatformServiceAccounts",
		"/hypershell.v1.GatewayService/ListGateways",
		"/grpc.health.v1.Health/Check",
	} {
		if IsControlPlaneOnlyMethod(method) {
			t.Fatalf("IsControlPlaneOnlyMethod(%s) = true, want false", method)
		}
	}
}
