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

const updateRepositoryMethod = "/hypershell.v1.RepositoryService/UpdateRepository"

// The import reconciler may write only the status of the Repository it
// reconciles; every other UpdateRepository is PermissionDenied.
// Verifies: SEC-RBAC-38.08
func TestAuthorizeControlPlaneGRPC_RepositoryStatusWrite(t *testing.T) {
	imports := fakeImportResolver{known: map[string]bool{"repo-1": true, "repo-2": true}}
	tests := []struct {
		name string
		ctx  context.Context
		req  *pb.UpdateRepositoryRequest
		want codes.Code
	}{
		{"status of the reconciled repository", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x")}, codes.OK},
		{"clearing the status", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("")}, codes.OK},
		{"another repository", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-2", Status: strPtr("x")}, codes.PermissionDenied},
		{"also sets default_branch", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x"), DefaultBranch: strPtr("dev")}, codes.PermissionDenied},
		{"also sets import_path", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x"), ImportPath: strPtr("other")}, codes.PermissionDenied},
		{"also sets secret_source_id", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x"), SecretSourceId: strPtr("ss-2")}, codes.PermissionDenied},
		{"sets no status", importCtx("repo-1"), &pb.UpdateRepositoryRequest{Id: "repo-1"}, codes.PermissionDenied},
		{"without import metadata", context.Background(), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x")}, codes.PermissionDenied},
		{"unknown repository", importCtx("ghost"), &pb.UpdateRepositoryRequest{Id: "ghost", Status: strPtr("x")}, codes.PermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := status.Code(authorizeControlPlaneGRPC(tt.ctx, "cluster-1", updateRepositoryMethod, tt.req, nil, imports))
			if got != tt.want {
				t.Fatalf("code = %s, want %s", got, tt.want)
			}
		})
	}

	t.Run("a failed repository lookup is Unavailable", func(t *testing.T) {
		failing := fakeImportResolver{err: errors.New("db down")}
		req := &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x")}
		if got := status.Code(authorizeControlPlaneGRPC(importCtx("repo-1"), "cluster-1", updateRepositoryMethod, req, nil, failing)); got != codes.Unavailable {
			t.Fatalf("code = %s, want Unavailable", got)
		}
	})

	for _, m := range []string{"CreateRepository", "DeleteRepository"} {
		t.Run(m+" stays denied with import metadata", func(t *testing.T) {
			if got := status.Code(authorizeControlPlaneGRPC(importCtx("repo-1"), "cluster-1", "/hypershell.v1.RepositoryService/"+m, nil, nil, imports)); got != codes.PermissionDenied {
				t.Fatalf("code = %s, want PermissionDenied", got)
			}
		})
	}
}

// A user caller, a platform:admin included, gets PermissionDenied from every
// Repository write over gRPC, a status-only update included.
// Verifies: SEC-RBAC-38.08
func TestAuthorizeUserGRPC_RepositoryStatusWriteDenied(t *testing.T) {
	req := &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x")}
	for _, bindings := range [][]BindingSummary{{adminBinding}, {creatorBinding}, nil} {
		if got := status.Code(authorizeUserGRPC(updateRepositoryMethod, req, bindings)); got != codes.PermissionDenied {
			t.Fatalf("authorizeUserGRPC(%v) = %s, want PermissionDenied", bindings, got)
		}
	}
}

// The bootstrap allowlist does not reach Repository writes: an allowlisted
// account that is not a registered control plane is not the import reconciler.
// Verifies: SEC-RBAC-09
func TestUnaryInterceptor_AllowlistDeniedRepositoryWrites(t *testing.T) {
	const sa = "service-account-hypershell-bootstrap"
	interceptor := RBACUnaryInterceptor(fakeLookup{}, fakeProvisioner{userID: "user-1"}, nil, nil, nil, nil, nil, AuthzConfig{EnforceRBAC: true, ServiceAccounts: []string{sa}})
	cases := []struct {
		method string
		req    interface{}
	}{
		{"/hypershell.v1.RepositoryService/CreateRepository", &pb.CreateRepositoryRequest{}},
		{updateRepositoryMethod, &pb.UpdateRepositoryRequest{Id: "repo-1", Status: strPtr("x")}},
		{"/hypershell.v1.RepositoryService/DeleteRepository", &pb.DeleteRepositoryRequest{Id: "repo-1"}},
	}
	for _, c := range cases {
		called := false
		_, err := interceptor(auth.SetUsernameContext(importCtx("repo-1"), sa), c.req, &grpc.UnaryServerInfo{FullMethod: c.method},
			func(context.Context, interface{}) (interface{}, error) {
				called = true
				return nil, nil
			})
		if status.Code(err) != codes.PermissionDenied || called {
			t.Fatalf("%s: code = %s, handler called = %v; want PermissionDenied and no call", c.method, status.Code(err), called)
		}
	}
	// Reads stay on the allowlist.
	_, err := interceptor(auth.SetUsernameContext(context.Background(), sa), &pb.ListRepositoriesRequest{}, &grpc.UnaryServerInfo{FullMethod: "/hypershell.v1.RepositoryService/ListRepositories"},
		func(context.Context, interface{}) (interface{}, error) { return nil, nil })
	if err != nil {
		t.Fatalf("allowlisted ListRepositories = %v, want nil", err)
	}
}

func TestIsRepositoryStatusOnlyUpdate(t *testing.T) {
	if IsRepositoryStatusOnlyUpdate(nil) {
		t.Fatal("nil request is not a status-only update")
	}
	if !IsRepositoryStatusOnlyUpdate(&pb.UpdateRepositoryRequest{Id: "r", Status: strPtr("")}) {
		t.Fatal("empty status is a status-only update")
	}
	if IsRepositoryStatusOnlyUpdate(&pb.UpdateRepositoryRequest{Id: "r", Status: strPtr("x"), ImportPath: strPtr("")}) {
		t.Fatal("a request that sets import_path is not status-only")
	}
}
