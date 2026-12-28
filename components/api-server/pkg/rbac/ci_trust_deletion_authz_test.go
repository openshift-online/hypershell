package rbac

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

func ciTrustSvc(method string) string { return "/hypershell.v1.CITrustService/" + method }

// Verifies: SEC-RBAC-27.06
// Verifies: SEC-RBAC-27.07
func TestControlPlaneCITrustDeletionCallsAreOwnClusterScoped(t *testing.T) {
	ctx := grpcCallerContext(t, spokeUsername, spokeSub)
	tests := []struct {
		name   string
		method string
		req    interface{}
		want   codes.Code
	}{
		{"finalize own-cluster tombstone", ciTrustSvc("FinalizeCITrustDeletion"), &pb.FinalizeCITrustDeletionRequest{Id: "ct-tomb-own"}, codes.OK},
		{"finalize foreign-cluster tombstone", ciTrustSvc("FinalizeCITrustDeletion"), &pb.FinalizeCITrustDeletionRequest{Id: "ct-tomb-foreign"}, codes.PermissionDenied},
		// An unknown id passes authorization; the handler answers NOT_FOUND,
		// which the control plane treats as already finalized (PLAT-CITR-29).
		{"finalize unknown trust", ciTrustSvc("FinalizeCITrustDeletion"), &pb.FinalizeCITrustDeletionRequest{Id: "ct-missing"}, codes.OK},
		{"finalize without id", ciTrustSvc("FinalizeCITrustDeletion"), &pb.FinalizeCITrustDeletionRequest{}, codes.InvalidArgument},
		{"list own-cluster pending", ciTrustSvc("ListPendingCITrustRevocations"), &pb.ListPendingCITrustRevocationsRequest{ClusterId: "cluster-spoke3"}, codes.OK},
		{"list foreign-cluster pending", ciTrustSvc("ListPendingCITrustRevocations"), &pb.ListPendingCITrustRevocationsRequest{ClusterId: "cluster-other"}, codes.PermissionDenied},
		{"list pending without cluster", ciTrustSvc("ListPendingCITrustRevocations"), &pb.ListPendingCITrustRevocationsRequest{}, codes.PermissionDenied},
		{"get trust including deleted (fleet-wide read)", ciTrustSvc("GetCITrust"), &pb.GetCITrustRequest{Id: "ct-tomb-foreign", IncludeDeleted: true}, codes.OK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called, err := runUnary(t, registeredSpokes(), fakeLookup{}, nil, enforcedWithAllowlist, ctx, tc.method, tc.req)
			if got := status.Code(err); got != tc.want {
				t.Fatalf("code = %s, want %s (err=%v)", got, tc.want, err)
			}
			if called != (tc.want == codes.OK) {
				t.Fatalf("handler called = %v, want %v", called, tc.want == codes.OK)
			}
		})
	}
}

// Verifies: SEC-RBAC-27.08
func TestNonControlPlaneCallerCannotUseCITrustDeletionCalls(t *testing.T) {
	admin := fakeLookup{bindings: []BindingSummary{{RoleName: "platform:admin", Scope: "global"}, ownerOf("gw-own"), creatorBinding}}
	callers := map[string]context.Context{
		"platform admin user":            grpcCallerContext(t, "human-admin", "human-sub"),
		"allowlisted unregistered sa":    grpcCallerContext(t, hubSA, "hub-unregistered-sub"),
		"unauthenticated registered sub": bearerContext(t, spokeSub),
	}
	calls := []struct {
		method string
		req    interface{}
	}{
		{ciTrustSvc("GetCITrust"), &pb.GetCITrustRequest{Id: "ct-own", IncludeDeleted: true}},
		{ciTrustSvc("ListPendingCITrustRevocations"), &pb.ListPendingCITrustRevocationsRequest{ClusterId: "cluster-spoke3"}},
		{ciTrustSvc("FinalizeCITrustDeletion"), &pb.FinalizeCITrustDeletionRequest{Id: "ct-tomb-own"}},
	}
	for name, ctx := range callers {
		for _, c := range calls {
			t.Run(name+c.method, func(t *testing.T) {
				called, err := runUnary(t, registeredSpokes(), admin, nil, enforcedWithAllowlist, ctx, c.method, c.req)
				if called || status.Code(err) != codes.PermissionDenied {
					t.Fatalf("handler=%v code=%s, want PermissionDenied", called, status.Code(err))
				}
			})
		}
	}

	// A platform:admin may still read a live trust over gRPC without include_deleted.
	ctx := grpcCallerContext(t, "human-admin", "human-sub")
	if called, err := runUnary(t, registeredSpokes(), admin, nil, enforcedWithAllowlist, ctx, ciTrustSvc("GetCITrust"), &pb.GetCITrustRequest{Id: "ct-own"}); err != nil || !called {
		t.Fatalf("platform admin live GetCITrust: handler=%v err=%v", called, err)
	}
}
