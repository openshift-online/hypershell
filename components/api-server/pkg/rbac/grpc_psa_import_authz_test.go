package rbac

import (
	"context"
	"errors"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

func psaImportMethods() []struct {
	method string
	req    interface{}
} {
	svc := func(name string) string { return "/hypershell.v1.PlatformServiceAccountService/" + name }
	return []struct {
		method string
		req    interface{}
	}{
		{svc("ListPlatformServiceAccounts"), &pb.ListPlatformServiceAccountsRequest{}},
		{svc("GetPlatformServiceAccount"), &pb.GetPlatformServiceAccountRequest{Id: "psa-1"}},
		{svc("CreatePlatformServiceAccount"), &pb.CreatePlatformServiceAccountRequest{Name: "ci-bot"}},
		{svc("UpdatePlatformServiceAccount"), &pb.UpdatePlatformServiceAccountRequest{Id: "psa-1"}},
		{svc("DeletePlatformServiceAccount"), &pb.DeletePlatformServiceAccountRequest{Id: "psa-1"}},
		{svc("DisablePlatformServiceAccount"), &pb.DisablePlatformServiceAccountRequest{Id: "psa-1"}},
	}
}

// A user caller, a platform:admin included, gets PermissionDenied from every
// method of the import write path.
// Verifies: PLAT-PSA-28, SEC-RBAC-38
func TestAuthorizeUserGRPC_PlatformServiceAccountImportDenied(t *testing.T) {
	for _, m := range psaImportMethods() {
		for _, bindings := range [][]BindingSummary{{adminBinding}, {creatorBinding}, nil} {
			if got := status.Code(authorizeUserGRPC(m.method, m.req, bindings)); got != codes.PermissionDenied {
				t.Fatalf("authorizeUserGRPC(%s, %v) = %s, want PermissionDenied", m.method, bindings, got)
			}
		}
	}
}

// A registered control plane is authorized on every method only with the
// metadata of an existing Repository; a failed lookup is Unavailable.
// Verifies: PLAT-PSA-28, SEC-RBAC-09
func TestAuthorizeControlPlaneGRPC_PlatformServiceAccountImport(t *testing.T) {
	imports := fakeImportResolver{known: map[string]bool{"repo-1": true}}
	for _, m := range psaImportMethods() {
		if err := authorizeControlPlaneGRPC(importCtx("repo-1"), "cluster-1", m.method, m.req, nil, imports); err != nil {
			t.Fatalf("%s with a valid binding = %v, want nil", m.method, err)
		}
		if got := status.Code(authorizeControlPlaneGRPC(context.Background(), "cluster-1", m.method, m.req, nil, imports)); got != codes.PermissionDenied {
			t.Fatalf("%s without metadata = %s, want PermissionDenied", m.method, got)
		}
		if got := status.Code(authorizeControlPlaneGRPC(importCtx("repo-x"), "cluster-1", m.method, m.req, nil, imports)); got != codes.PermissionDenied {
			t.Fatalf("%s with an unknown repository = %s, want PermissionDenied", m.method, got)
		}
		failing := fakeImportResolver{err: errors.New("db down")}
		if got := status.Code(authorizeControlPlaneGRPC(importCtx("repo-1"), "cluster-1", m.method, m.req, nil, failing)); got != codes.Unavailable {
			t.Fatalf("%s with a failed lookup = %s, want Unavailable", m.method, got)
		}
	}
}

// A bootstrap-allowlisted account that is not a registered control plane is
// not the import identity, so even the read methods are denied.
// Verifies: PLAT-PSA-28, SEC-RBAC-38
func TestUnaryInterceptor_AllowlistDeniedPlatformServiceAccountImport(t *testing.T) {
	const sa = "service-account-hypershell-control-plane"
	interceptor := RBACUnaryInterceptor(fakeLookup{bindings: []BindingSummary{adminBinding}}, fakeProvisioner{userID: "user-1"}, nil, nil, nil, nil, nil, AuthzConfig{EnforceRBAC: true, ServiceAccounts: []string{sa}})
	for _, m := range psaImportMethods() {
		for _, username := range []string{sa, "platform-admin"} {
			ctx := auth.SetUsernameContext(importCtx("repo-1"), username)
			_, err := interceptor(ctx, m.req, &grpc.UnaryServerInfo{FullMethod: m.method},
				func(context.Context, interface{}) (interface{}, error) { return nil, nil })
			if got := status.Code(err); got != codes.PermissionDenied {
				t.Fatalf("%s by %s = %s, want PermissionDenied", m.method, username, got)
			}
		}
	}
}
