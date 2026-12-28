package rbac

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/gorilla/mux"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
)

// These tests cover the control-plane identity exemption
// (control_plane_identity.go): a caller whose JWT sub is a registered
// ManagedCluster is treated like an RBAC_SERVICE_ACCOUNTS entry.

const (
	spokeSub      = "spoke3-sub"
	spokeUsername = "service-account-hypershell-hyp201-spoke3"
	hubSA         = "service-account-hypershell-control-plane"
	watchGateways = "/hypershell.v1.GatewayService/WatchGateways"
)

var controlPlaneOnlyMethods = []string{
	"/hypershell.v1.GatewayService/AdjustActiveSandboxCount",
	"/hypershell.v1.GatewayService/SetActiveSandboxCount",
	"/hypershell.v1.GatewayService/SetGatewayVersion",
	"/hypershell.v1.GatewayService/ReportSandboxEvents",
	"/hypershell.v1.GatewayService/FinalizeGatewayDeletion",
}

type fakeActivityRecorder struct{ users []string }

func (f *fakeActivityRecorder) RecordDailyActivity(_ context.Context, userID string, _ time.Time) {
	f.users = append(f.users, userID)
}

func registeredSpokes() *fakeResolver {
	return &fakeResolver{clusters: map[string]string{spokeSub: "cluster-spoke3"}}
}

// fakeGateways places gw-own (namespace ns-own) on the spoke's cluster and
// gw-foreign (ns-foreign) on another. gw-own-tombstone and gw-foreign-tombstone
// are the soft-deleted counterparts used for the FinalizeGatewayDeletion
// own-cluster-tombstone authorization (GTW-DEL-10); gw-own and gw-foreign are live.
type fakeGateways struct{ err error }

func (f fakeGateways) GatewayClusterID(_ context.Context, id string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	switch id {
	case "gw-own", "gw-own-tombstone":
		return "cluster-spoke3", true, nil
	case "gw-foreign", "gw-foreign-tombstone":
		return "cluster-other", true, nil
	}
	return "", false, nil
}

// GatewayTombstoneClusterID reports a cluster only for a soft-deleted (tombstone)
// gateway; a live gateway or an unknown id is not a tombstone.
func (f fakeGateways) GatewayTombstoneClusterID(_ context.Context, id string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	switch id {
	case "gw-own-tombstone":
		return "cluster-spoke3", true, nil
	case "gw-foreign-tombstone":
		return "cluster-other", true, nil
	}
	return "", false, nil
}

func (f fakeGateways) NamespaceClusterID(_ context.Context, ns string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	switch ns {
	case "ns-own":
		return "cluster-spoke3", true, nil
	case "ns-foreign":
		return "cluster-other", true, nil
	}
	return "", false, nil
}

// CITrustGatewayClusterID maps a CITrust to its gateway's cluster: ct-own's
// gateway is on the spoke's cluster, ct-foreign's is on another.
func (f fakeGateways) CITrustGatewayClusterID(_ context.Context, id string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	switch id {
	case "ct-own":
		return "cluster-spoke3", true, nil
	case "ct-foreign":
		return "cluster-other", true, nil
	}
	return "", false, nil
}

// CITrustRevocationClusterID resolves CITrusts with tombstones: ct-tomb-own
// is a tombstone of the spoke's cluster, ct-tomb-foreign one of another, and
// the live trusts resolve to their gateway's cluster.
func (f fakeGateways) CITrustRevocationClusterID(ctx context.Context, id string) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	switch id {
	case "ct-tomb-own":
		return "cluster-spoke3", true, nil
	case "ct-tomb-foreign":
		return "cluster-other", true, nil
	}
	return f.CITrustGatewayClusterID(ctx, id)
}

// grpcCallerContext is an authenticated gRPC caller: the framework auth
// interceptor has set the username, and the bearer token carries sub.
func grpcCallerContext(t *testing.T, username, sub string) context.Context {
	t.Helper()
	return auth.SetUsernameContext(bearerContext(t, sub), username)
}

func runUnary(t *testing.T, resolver RegisteredClusterResolver, lookup RoleBindingLookup, recorder DailyActivityRecorder, config AuthzConfig, ctx context.Context, method string, req interface{}) (bool, error) {
	t.Helper()
	interceptor := RBACUnaryInterceptor(lookup, fakeProvisioner{userID: "user-1"}, nil, recorder, resolver, fakeGateways{}, nil, config)
	called := false
	_, err := interceptor(ctx, req, &grpc.UnaryServerInfo{FullMethod: method}, func(context.Context, interface{}) (interface{}, error) {
		called = true
		return "ok", nil
	})
	return called, err
}

func runStream(t *testing.T, resolver RegisteredClusterResolver, lookup RoleBindingLookup, config AuthzConfig, ctx context.Context, method string) (bool, error) {
	t.Helper()
	interceptor := RBACStreamInterceptor(lookup, fakeProvisioner{userID: "user-1"}, nil, nil, resolver, fakeGateways{}, nil, config)
	called := false
	err := interceptor(nil, &fakeServerStream{ctx: ctx}, &grpc.StreamServerInfo{FullMethod: method}, func(interface{}, grpc.ServerStream) error {
		called = true
		return nil
	})
	return called, err
}

var enforcedWithAllowlist = AuthzConfig{EnforceRBAC: true, ServiceAccounts: []string{hubSA}}

// A control plane reports the service inventory and the routing observation
// only for gateways on its own cluster. A report for another cluster's gateway
// is denied before the handler runs, so the stored inventory and routing
// record stay unchanged.
// Verifies: OSG-SVCX-07.01, OSG-SVXT-01
func TestServiceReportsAreBoundToTheCallerCluster(t *testing.T) {
	ctx := grpcCallerContext(t, spokeUsername, spokeSub)
	tests := []struct {
		name   string
		method string
		req    interface{}
		want   codes.Code
	}{
		{"leases for own cluster", gatewaySvc("SyncServiceLeases"), &pb.SyncServiceLeasesRequest{ClusterId: "cluster-spoke3"}, codes.OK},
		{"leases for foreign cluster", gatewaySvc("SyncServiceLeases"), &pb.SyncServiceLeasesRequest{ClusterId: "other"}, codes.PermissionDenied},
		{"inventory for own namespace", gatewaySvc("SyncServices"), &pb.SyncServicesRequest{Namespace: "ns-own"}, codes.OK},
		{"inventory for foreign namespace", gatewaySvc("SyncServices"), &pb.SyncServicesRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"routing for own namespace", gatewaySvc("ReportServiceRouting"), &pb.ReportServiceRoutingRequest{Namespace: "ns-own"}, codes.OK},
		{"routing for foreign namespace", gatewaySvc("ReportServiceRouting"), &pb.ReportServiceRoutingRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called, err := runUnary(t, registeredSpokes(), fakeLookup{}, nil, enforcedWithAllowlist, ctx, tt.method, tt.req)
			if got := status.Code(err); got != tt.want || called != (tt.want == codes.OK) {
				t.Fatalf("handler=%v code=%s, want %s", called, got, tt.want)
			}
		})
	}

	// A report carrying the declarative-import Repository mark is still a
	// controller report, not an import write: it stays bound to the caller's
	// cluster even when the marked Repository exists and allows import.
	md, _ := metadata.FromIncomingContext(ctx)
	md = md.Copy()
	md.Set(ImportRepositoryMetadataKey, "repo-1")
	importMarked := metadata.NewIncomingContext(ctx, md)
	imports := fakeImportResolver{known: map[string]bool{"repo-1": true}}
	interceptor := RBACUnaryInterceptor(fakeLookup{}, fakeProvisioner{userID: "user-1"}, nil, nil, registeredSpokes(), fakeGateways{}, imports, enforcedWithAllowlist)
	importTests := []struct {
		name   string
		method string
		req    interface{}
		want   codes.Code
	}{
		{"import-marked inventory for own namespace", gatewaySvc("SyncServices"), &pb.SyncServicesRequest{Namespace: "ns-own"}, codes.OK},
		{"import-marked inventory for foreign namespace", gatewaySvc("SyncServices"), &pb.SyncServicesRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"import-marked routing for own namespace", gatewaySvc("ReportServiceRouting"), &pb.ReportServiceRoutingRequest{Namespace: "ns-own"}, codes.OK},
		{"import-marked routing for foreign namespace", gatewaySvc("ReportServiceRouting"), &pb.ReportServiceRoutingRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"import-marked events for foreign namespace", gatewaySvc("ReportSandboxEvents"), &pb.ReportSandboxEventsRequest{Namespace: "ns-foreign", SandboxName: "writer"}, codes.PermissionDenied},
		{"import-marked adjust for foreign namespace", gatewaySvc("AdjustActiveSandboxCount"), &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"import-marked set count for foreign namespace", gatewaySvc("SetActiveSandboxCount"), &pb.SetActiveSandboxCountRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"import-marked version of foreign gateway", gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-foreign"}, codes.PermissionDenied},
		{"import-marked finalize of foreign tombstone", gatewaySvc("FinalizeGatewayDeletion"), &pb.FinalizeGatewayDeletionRequest{Id: "gw-foreign-tombstone"}, codes.PermissionDenied},
	}
	for _, tt := range importTests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			_, err := interceptor(importMarked, tt.req, &grpc.UnaryServerInfo{FullMethod: tt.method}, func(context.Context, interface{}) (interface{}, error) {
				called = true
				return "ok", nil
			})
			if got := status.Code(err); got != tt.want || called != (tt.want == codes.OK) {
				t.Fatalf("handler=%v code=%s, want %s", called, got, tt.want)
			}
		})
	}
}

// A registered control plane needs no role bindings. Its GetGateway is a
// fleet-wide read (any cluster's gateway, no NOT_FOUND), while its gateway
// writes, status writes, and record deletion stay scoped to its own cluster.
// Verifies: PLAT-CLUS-11.02, PLAT-CLUS-11.06, PLAT-CLUS-03.02, OSG-SEVT-02.02
func TestRegisteredClusterIsScopedToItsCluster(t *testing.T) {
	ctx := grpcCallerContext(t, spokeUsername, spokeSub)
	tests := []struct {
		name   string
		method string
		req    interface{}
		want   codes.Code
	}{
		{"get own gateway", gatewaySvc("GetGateway"), &pb.GetGatewayRequest{Id: "gw-own"}, codes.OK},
		// PLAT-CLUS-11.06: GetGateway is a fleet-wide read for a control-plane
		// identity. A foreign-cluster gateway is authorized (NOT NOT_FOUND); the
		// authz layer no longer hides its existence. A genuinely missing gateway
		// also passes authz here (the handler returns the real not-found).
		{"get foreign gateway (fleet-wide read)", gatewaySvc("GetGateway"), &pb.GetGatewayRequest{Id: "gw-foreign"}, codes.OK},
		{"get unknown gateway (fleet-wide read)", gatewaySvc("GetGateway"), &pb.GetGatewayRequest{Id: "gw-missing"}, codes.OK},
		{"update own gateway", gatewaySvc("UpdateGateway"), &pb.UpdateGatewayRequest{Id: "gw-own"}, codes.OK},
		{"update own gateway keeping its cluster", gatewaySvc("UpdateGateway"), &pb.UpdateGatewayRequest{Id: "gw-own", ClusterId: strPtr("cluster-spoke3")}, codes.OK},
		{"move own gateway to another cluster", gatewaySvc("UpdateGateway"), &pb.UpdateGatewayRequest{Id: "gw-own", ClusterId: strPtr("cluster-other")}, codes.PermissionDenied},
		{"update foreign gateway", gatewaySvc("UpdateGateway"), &pb.UpdateGatewayRequest{Id: "gw-foreign"}, codes.PermissionDenied},
		{"pull foreign gateway onto own cluster", gatewaySvc("UpdateGateway"), &pb.UpdateGatewayRequest{Id: "gw-foreign", ClusterId: strPtr("cluster-spoke3")}, codes.PermissionDenied},
		{"version of own gateway", gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-own"}, codes.OK},
		{"version of foreign gateway", gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-foreign"}, codes.PermissionDenied},
		{"adjust own namespace", gatewaySvc("AdjustActiveSandboxCount"), &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-own"}, codes.OK},
		{"adjust foreign namespace", gatewaySvc("AdjustActiveSandboxCount"), &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"set foreign namespace", gatewaySvc("SetActiveSandboxCount"), &pb.SetActiveSandboxCountRequest{Namespace: "ns-foreign"}, codes.PermissionDenied},
		{"report own namespace", gatewaySvc("ReportSandboxEvents"), &pb.ReportSandboxEventsRequest{Namespace: "ns-own", SandboxName: "writer"}, codes.OK},
		{"report foreign namespace", gatewaySvc("ReportSandboxEvents"), &pb.ReportSandboxEventsRequest{Namespace: "ns-foreign", SandboxName: "writer"}, codes.PermissionDenied},
		{"adjust namespace without a live gateway (service no-op)", gatewaySvc("AdjustActiveSandboxCount"), &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-gone"}, codes.OK},
		{"create gateway", gatewaySvc("CreateGateway"), &pb.CreateGatewayRequest{}, codes.PermissionDenied},
		{"delete gateway", gatewaySvc("DeleteGateway"), &pb.DeleteGatewayRequest{Id: "gw-own"}, codes.PermissionDenied},
		// GTW-DEL-10 / SEC-RBAC-09.10 / PLAT-CLUS-11.07: FinalizeGatewayDeletion is
		// authorized only for an own-cluster tombstone. A live gateway, a
		// foreign-cluster tombstone, and an unknown id are all PERMISSION_DENIED, and
		// the DeleteGateway denial above stays even for the own-cluster tombstone.
		{"finalize own tombstone", gatewaySvc("FinalizeGatewayDeletion"), &pb.FinalizeGatewayDeletionRequest{Id: "gw-own-tombstone"}, codes.OK},
		{"finalize live own gateway", gatewaySvc("FinalizeGatewayDeletion"), &pb.FinalizeGatewayDeletionRequest{Id: "gw-own"}, codes.PermissionDenied},
		{"finalize foreign tombstone", gatewaySvc("FinalizeGatewayDeletion"), &pb.FinalizeGatewayDeletionRequest{Id: "gw-foreign-tombstone"}, codes.PermissionDenied},
		{"finalize unknown id", gatewaySvc("FinalizeGatewayDeletion"), &pb.FinalizeGatewayDeletionRequest{Id: "gw-missing"}, codes.PermissionDenied},
		{"delete own tombstone still denied", gatewaySvc("DeleteGateway"), &pb.DeleteGatewayRequest{Id: "gw-own-tombstone"}, codes.PermissionDenied},
		{"list gateways", gatewaySvc("ListGateways"), &pb.ListGatewaysRequest{}, codes.OK},
		{"delete own cluster record", "/hypershell.v1.ManagedClusterService/DeleteManagedCluster", &pb.DeleteManagedClusterRequest{Id: "cluster-spoke3"}, codes.OK},
		{"delete another cluster record", "/hypershell.v1.ManagedClusterService/DeleteManagedCluster", &pb.DeleteManagedClusterRequest{Id: "cluster-other"}, codes.PermissionDenied},
		{"rename own cluster record", "/hypershell.v1.ManagedClusterService/UpdateManagedCluster", &pb.UpdateManagedClusterRequest{Id: "cluster-spoke3"}, codes.PermissionDenied},
		{"list role bindings", "/hypershell.v1.RoleBindingService/ListRoleBindings", &pb.ListRoleBindingsRequest{}, codes.OK},
		{"unknown service", "/hypershell.v1.SomethingNew/DoIt", nil, codes.PermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called, err := runUnary(t, registeredSpokes(), fakeLookup{}, nil, enforcedWithAllowlist, ctx, tt.method, tt.req)
			if got := status.Code(err); got != tt.want || called != (tt.want == codes.OK) {
				t.Fatalf("handler=%v code=%s, want %s", called, got, tt.want)
			}
		})
	}

	for _, method := range []string{watchGateways, gatewaySvc("WatchGateways"), "/hypershell.v1.ManagedClusterService/WatchManagedClusters"} {
		if called, err := runStream(t, registeredSpokes(), fakeLookup{}, enforcedWithAllowlist, ctx, method); err != nil || !called {
			t.Fatalf("stream %s: handler=%v err=%v", method, called, err)
		}
	}
}

// TestControlPlaneGetGatewayIsFleetWideButWritesStayScoped pins the three-part
// contract of the fleet-wide GetGateway read (PLAT-CLUS-11.06, SEC-RBAC-09):
//
//  1. a control-plane identity registered on cluster-spoke3 MAY GetGateway a
//     gateway owned by another cluster (gw-foreign) and gets the gateway, not
//     NOT_FOUND. This is what unblocks the hub reconciler resolving a
//     spoke-placed gateway's client id (e.g. a CITrust on another cluster).
//  2. the fleet-wide read is ONLY for the control-plane identity: a
//     non-control-plane caller with no access to that gateway STILL gets
//     NOT_FOUND, so existence-hiding on the user path is preserved.
//  3. a control-plane WRITE to that same foreign gateway is STILL denied with
//     PERMISSION_DENIED; widening the read does not widen any write.
//
// Verifies: PLAT-CLUS-11.06, PLAT-CLUS-11.02
func TestControlPlaneGetGatewayIsFleetWideButWritesStayScoped(t *testing.T) {
	cpCtx := grpcCallerContext(t, spokeUsername, spokeSub)
	foreign := &pb.GetGatewayRequest{Id: "gw-foreign"}

	// 1. Control-plane fleet-wide read of a foreign-cluster gateway.
	if called, err := runUnary(t, registeredSpokes(), fakeLookup{}, nil, enforcedWithAllowlist, cpCtx, gatewaySvc("GetGateway"), foreign); !called || err != nil {
		t.Fatalf("control-plane GetGateway on a foreign gateway: handler=%v err=%v, want reached with no error", called, err)
	}

	// 2. A non-control-plane caller with no binding on that gateway still gets
	//    NOT_FOUND (existence-hiding preserved on the user path).
	if got := status.Code(authorizeUserGRPC(gatewaySvc("GetGateway"), foreign, nil)); got != codes.NotFound {
		t.Fatalf("user GetGateway without access = %s, want NotFound (existence-hiding)", got)
	}
	if got := status.Code(authorizeUserGRPC(gatewaySvc("GetGateway"), foreign, []BindingSummary{creatorBinding})); got != codes.NotFound {
		t.Fatalf("creator GetGateway on another gateway = %s, want NotFound (existence-hiding)", got)
	}

	// 3. Control-plane writes to the same foreign gateway stay PERMISSION_DENIED.
	for _, w := range []struct {
		method string
		req    interface{}
	}{
		{gatewaySvc("UpdateGateway"), &pb.UpdateGatewayRequest{Id: "gw-foreign"}},
		{gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-foreign"}},
	} {
		if called, err := runUnary(t, registeredSpokes(), fakeLookup{}, nil, enforcedWithAllowlist, cpCtx, w.method, w.req); called || status.Code(err) != codes.PermissionDenied {
			t.Fatalf("control-plane %s on a foreign gateway: handler=%v code=%s, want PermissionDenied", w.method, called, status.Code(err))
		}
	}
}

// The allowlist no longer outranks registration: an allowlisted account that
// registered is scoped like any control plane.
func TestAllowlistedAndRegisteredIsScoped(t *testing.T) {
	resolver := &fakeResolver{clusters: map[string]string{"hub-sub": "cluster-spoke3"}}
	ctx := grpcCallerContext(t, hubSA, "hub-sub")
	if called, err := runUnary(t, resolver, fakeLookup{}, nil, enforcedWithAllowlist, ctx, gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-foreign"}); called || status.Code(err) != codes.PermissionDenied {
		t.Fatalf("registered allowlisted account on a foreign gateway: handler=%v code=%s", called, status.Code(err))
	}
	if called, err := runUnary(t, resolver, fakeLookup{}, nil, enforcedWithAllowlist, ctx, gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-own"}); err != nil || !called {
		t.Fatalf("registered allowlisted account on its own gateway: handler=%v err=%v", called, err)
	}
}

// Verifies: PLAT-CLUS-11.03
func TestUnregisteredCallerStillDeniedControlPlaneOnlyMethods(t *testing.T) {
	owner := fakeLookup{bindings: []BindingSummary{ownerOf("gw-own"), creatorBinding}}
	cases := map[string]context.Context{
		"unregistered sub": grpcCallerContext(t, "human-owner", "human-sub"),
		// The token names a registered subject but the auth interceptor set no
		// username: never a control-plane identity.
		"unauthenticated": bearerContext(t, spokeSub),
	}
	reqs := map[string]interface{}{
		controlPlaneOnlyMethods[0]: &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-own"},
		controlPlaneOnlyMethods[1]: &pb.SetActiveSandboxCountRequest{Namespace: "ns-own"},
		controlPlaneOnlyMethods[2]: &pb.SetGatewayVersionRequest{Id: "gw-own"},
		controlPlaneOnlyMethods[3]: &pb.ReportSandboxEventsRequest{Namespace: "ns-own", SandboxName: "writer"},
		controlPlaneOnlyMethods[4]: &pb.FinalizeGatewayDeletionRequest{Id: "gw-own-tombstone"},
	}
	for name, ctx := range cases {
		for _, method := range controlPlaneOnlyMethods {
			t.Run(name+method, func(t *testing.T) {
				called, err := runUnary(t, registeredSpokes(), owner, nil, enforcedWithAllowlist, ctx, method, reqs[method])
				if called || status.Code(err) != codes.PermissionDenied {
					t.Fatalf("unary: handler=%v code=%s, want PermissionDenied", called, status.Code(err))
				}
			})
		}
	}
}

// Verifies: PLAT-CLUS-11.04
func TestRegisteredClusterLookupErrorIsUnavailable(t *testing.T) {
	failing := &fakeResolver{err: errors.New("db down")}
	ctx := grpcCallerContext(t, spokeUsername, spokeSub)
	called, err := runUnary(t, failing, fakeLookup{}, nil, enforcedWithAllowlist, ctx, gatewaySvc("SetGatewayVersion"), &pb.SetGatewayVersionRequest{Id: "gw-own"})
	if called || status.Code(err) != codes.Unavailable {
		t.Fatalf("unary: handler=%v code=%s, want Unavailable", called, status.Code(err))
	}
	called, err = runStream(t, failing, fakeLookup{}, enforcedWithAllowlist, ctx, watchGateways)
	if called || status.Code(err) != codes.Unavailable {
		t.Fatalf("stream: handler=%v code=%s, want Unavailable", called, status.Code(err))
	}

	// An allowlisted account is resolved too (it may be registered, and then it
	// is scoped), so it also sees Unavailable, which a control plane retries.
	ctx = grpcCallerContext(t, hubSA, "hub-sub")
	if called, err := runUnary(t, failing, fakeLookup{}, nil, enforcedWithAllowlist, ctx, controlPlaneOnlyMethods[0], &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-own"}); called || status.Code(err) != codes.Unavailable {
		t.Fatalf("allowlisted account: handler=%v code=%s, want Unavailable", called, status.Code(err))
	}

	// A failing gateway lookup is Unavailable as well, never a grant.
	interceptor := RBACUnaryInterceptor(fakeLookup{}, fakeProvisioner{userID: "user-1"}, nil, nil, registeredSpokes(), fakeGateways{err: errors.New("db down")}, nil, enforcedWithAllowlist)
	_, err = interceptor(grpcCallerContext(t, spokeUsername, spokeSub), &pb.SetGatewayVersionRequest{Id: "gw-own"}, &grpc.UnaryServerInfo{FullMethod: gatewaySvc("SetGatewayVersion")},
		func(context.Context, interface{}) (interface{}, error) { return nil, nil })
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("gateway lookup failure: %v, want Unavailable", err)
	}
}

func TestNilResolverPreservesAllowlistOnlyBehaviour(t *testing.T) {
	ctx := grpcCallerContext(t, spokeUsername, spokeSub)
	if called, err := runUnary(t, nil, fakeLookup{}, nil, enforcedWithAllowlist, ctx, controlPlaneOnlyMethods[0], &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-own"}); called || status.Code(err) != codes.PermissionDenied {
		t.Fatalf("handler=%v code=%s, want PermissionDenied", called, status.Code(err))
	}
	if called, err := runStream(t, nil, fakeLookup{}, enforcedWithAllowlist, ctx, watchGateways); called || status.Code(err) != codes.PermissionDenied {
		t.Fatalf("stream without bindings: handler=%v code=%s, want PermissionDenied", called, status.Code(err))
	}
	// The allowlist still works on its own.
	ctx = grpcCallerContext(t, hubSA, "hub-sub")
	if called, err := runUnary(t, nil, fakeLookup{}, nil, enforcedWithAllowlist, ctx, controlPlaneOnlyMethods[0], &pb.AdjustActiveSandboxCountRequest{Namespace: "ns-own"}); err != nil || !called {
		t.Fatalf("allowlisted account: handler=%v err=%v", called, err)
	}
}

func TestRegisteredClusterNotRecordedAsDailyActiveGRPC(t *testing.T) {
	const listClusters = "/hypershell.v1.ManagedClusterService/ListManagedClusters"
	creator := fakeLookup{bindings: []BindingSummary{creatorBinding}}
	for _, config := range []AuthzConfig{enforcedWithAllowlist, {EnforceRBAC: false}} {
		recorder := &fakeActivityRecorder{}
		if _, err := runUnary(t, registeredSpokes(), creator, recorder, config, grpcCallerContext(t, spokeUsername, spokeSub), listClusters, &pb.ListManagedClustersRequest{}); err != nil {
			t.Fatalf("enforce=%v: registered call failed: %v", config.EnforceRBAC, err)
		}
		if len(recorder.users) != 0 {
			t.Fatalf("enforce=%v: registered cluster recorded as daily active: %v", config.EnforceRBAC, recorder.users)
		}
		if _, err := runUnary(t, registeredSpokes(), creator, recorder, config, grpcCallerContext(t, "human", "human-sub"), listClusters, &pb.ListManagedClustersRequest{}); err != nil {
			t.Fatalf("enforce=%v: user call failed: %v", config.EnforceRBAC, err)
		}
		if len(recorder.users) != 1 {
			t.Fatalf("enforce=%v: user not recorded: %v", config.EnforceRBAC, recorder.users)
		}
	}

	// With RBAC not enforced a lookup failure must not fail the call; it only
	// suppresses the record.
	recorder := &fakeActivityRecorder{}
	called, err := runUnary(t, &fakeResolver{err: errors.New("db down")}, creator, recorder, AuthzConfig{}, grpcCallerContext(t, spokeUsername, spokeSub), listClusters, &pb.ListManagedClustersRequest{})
	if err != nil || !called || len(recorder.users) != 0 {
		t.Fatalf("unenforced lookup failure: handler=%v err=%v recorded=%v", called, err, recorder.users)
	}
}

// HTTP: the REST path gets the daily-activity exemption but, like an
// allowlisted account, no role-binding bypass.

func serveREST(t *testing.T, resolver RegisteredClusterResolver, lookup RoleBindingLookup, recorder DailyActivityRecorder, config AuthzConfig, method, route, path string, claims jwt.MapClaims) (bool, int) {
	t.Helper()
	middleware := NewRBACAuthzMiddleware(lookup, config, recorder, resolver)
	reached := false
	router := mux.NewRouter()
	router.Handle(route, middleware.AuthorizeApi(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))).Methods(method)
	request := httptest.NewRequest(method, path, nil)
	ctx := context.WithValue(request.Context(), auth.ContextAuthKey, &jwt.Token{Claims: claims})
	ctx = context.WithValue(ctx, ContextUserIDKey, "user-id")
	recorder2 := httptest.NewRecorder()
	router.ServeHTTP(recorder2, request.WithContext(ctx))
	return reached, recorder2.Code
}

func spokeClaims() jwt.MapClaims {
	return jwt.MapClaims{"preferred_username": spokeUsername, "sub": spokeSub}
}

func TestAuthorizeApiRegisteredClusterNotRecordedAsDailyActive(t *testing.T) {
	creator := authorizationLookup{bindings: []BindingSummary{{RoleName: "gateway:creator", Scope: "global"}}}
	for _, config := range []AuthzConfig{{EnforceRBAC: true}, {EnforceRBAC: false}} {
		recorder := &fakeActivityRecorder{}
		reached, code := serveREST(t, registeredSpokes(), creator, recorder, config, http.MethodPost, "/api/hypershell/v1/gateways", "/api/hypershell/v1/gateways", spokeClaims())
		if !reached || code != http.StatusOK {
			t.Fatalf("enforce=%v: registered cluster with creator binding: reached=%v status=%d", config.EnforceRBAC, reached, code)
		}
		if len(recorder.users) != 0 {
			t.Fatalf("enforce=%v: registered cluster recorded as daily active: %v", config.EnforceRBAC, recorder.users)
		}

		// A human user is still recorded, and so is the spoke when no resolver
		// is wired (nil resolver keeps the old behaviour).
		serveREST(t, registeredSpokes(), creator, recorder, config, http.MethodPost, "/api/hypershell/v1/gateways", "/api/hypershell/v1/gateways", jwt.MapClaims{"preferred_username": "human", "sub": "human-sub"})
		serveREST(t, nil, creator, recorder, config, http.MethodPost, "/api/hypershell/v1/gateways", "/api/hypershell/v1/gateways", spokeClaims())
		if len(recorder.users) != 2 {
			t.Fatalf("enforce=%v: recorded %v, want the user and the unresolved spoke", config.EnforceRBAC, recorder.users)
		}
	}

	// A lookup failure never fails the request; it only suppresses the record.
	recorder := &fakeActivityRecorder{}
	reached, code := serveREST(t, &fakeResolver{err: errors.New("db down")}, creator, recorder, AuthzConfig{EnforceRBAC: true}, http.MethodPost, "/api/hypershell/v1/gateways", "/api/hypershell/v1/gateways", spokeClaims())
	if !reached || code != http.StatusOK || len(recorder.users) != 0 {
		t.Fatalf("lookup failure: reached=%v status=%d recorded=%v", reached, code, recorder.users)
	}
}

// A gateway services sub-route is 404 for a caller who cannot read the
// gateway and 403 for one who can read it but may not manage services.
// Verifies: SEC-RBAC-40
func TestAuthorizeApiGatewayServicesHidesUnreadableGateway(t *testing.T) {
	gw, other := "gw-1", "gw-2"
	config := AuthzConfig{EnforceRBAC: true}
	human := jwt.MapClaims{"preferred_username": "human", "sub": "human-sub"}
	routes := []struct{ method, route, path string }{
		{http.MethodPost, "/api/hypershell/v1/gateways/{id}/services/cutover", "/api/hypershell/v1/gateways/gw-1/services/cutover"},
		{http.MethodPost, "/api/hypershell/v1/gateways/{id}/services/restart", "/api/hypershell/v1/gateways/gw-1/services/restart"},
		{http.MethodPatch, "/api/hypershell/v1/gateways/{id}/services/{service_id}", "/api/hypershell/v1/gateways/gw-1/services/svc"},
		{http.MethodGet, "/api/hypershell/v1/gateways/{id}/services", "/api/hypershell/v1/gateways/gw-1/services"},
	}
	for name, tc := range map[string]struct {
		bindings []BindingSummary
		want     map[string]int
	}{
		"no binding":             {nil, map[string]int{http.MethodPost: http.StatusNotFound, http.MethodPatch: http.StatusNotFound, http.MethodGet: http.StatusNotFound}},
		"owner of other gateway": {[]BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &other}}, map[string]int{http.MethodPost: http.StatusNotFound, http.MethodPatch: http.StatusNotFound, http.MethodGet: http.StatusNotFound}},
		"viewer":                 {[]BindingSummary{{RoleName: "gateway:viewer", Scope: "gateway", GatewayID: &gw}}, map[string]int{http.MethodPost: http.StatusForbidden, http.MethodPatch: http.StatusForbidden, http.MethodGet: http.StatusOK}},
		"platform admin":         {[]BindingSummary{{RoleName: "platform:admin", Scope: "global"}}, map[string]int{http.MethodPost: http.StatusForbidden, http.MethodPatch: http.StatusOK, http.MethodGet: http.StatusOK}},
	} {
		for _, rt := range routes {
			_, code := serveREST(t, nil, authorizationLookup{bindings: tc.bindings}, nil, config, rt.method, rt.route, rt.path, human)
			if want := tc.want[rt.method]; code != want {
				t.Errorf("%s %s %s: status=%d, want %d", name, rt.method, rt.path, code, want)
			}
		}
	}
}

// A gateway PATCH that changes service_discovery_enabled is 404 for a caller
// who cannot read the gateway and 403 for a reader who may not manage it;
// a PATCH of other fields keeps its 403 (SEC-RBAC-36). The handler sees the
// body unchanged.
// Verifies: SEC-RBAC-40
func TestAuthorizeApiGatewayExposurePatchHidesUnreadableGateway(t *testing.T) {
	gw, other := "gw-1", "gw-2"
	const route, path = "/api/hypershell/v1/gateways/{id}", "/api/hypershell/v1/gateways/gw-1"
	human := jwt.MapClaims{"preferred_username": "human", "sub": "human-sub"}
	patch := func(bindings []BindingSummary, body string) (int, string) {
		t.Helper()
		middleware := NewRBACAuthzMiddleware(authorizationLookup{bindings: bindings}, AuthzConfig{EnforceRBAC: true}, nil, nil)
		var seen string
		router := mux.NewRouter()
		router.Handle(route, middleware.AuthorizeApi(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			seen = string(data)
			w.WriteHeader(http.StatusOK)
		}))).Methods(http.MethodPatch)
		request := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
		ctx := context.WithValue(request.Context(), auth.ContextAuthKey, &jwt.Token{Claims: human})
		ctx = context.WithValue(ctx, ContextUserIDKey, "user-id")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request.WithContext(ctx))
		return recorder.Code, seen
	}
	const exposure, rename = `{"service_discovery_enabled":false}`, `{"name":"renamed"}`
	for name, tc := range map[string]struct {
		bindings           []BindingSummary
		exposure, renaming int
	}{
		"no binding":             {nil, http.StatusNotFound, http.StatusForbidden},
		"owner of other gateway": {[]BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &other}}, http.StatusNotFound, http.StatusForbidden},
		"viewer":                 {[]BindingSummary{{RoleName: "gateway:viewer", Scope: "gateway", GatewayID: &gw}}, http.StatusForbidden, http.StatusForbidden},
		"owner":                  {[]BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &gw}}, http.StatusOK, http.StatusOK},
	} {
		code, seen := patch(tc.bindings, exposure)
		if code != tc.exposure {
			t.Errorf("%s: exposure PATCH status=%d, want %d", name, code, tc.exposure)
		}
		if code == http.StatusOK && seen != exposure {
			t.Errorf("%s: handler saw body %q, want %q", name, seen, exposure)
		}
		if code, _ := patch(tc.bindings, rename); code != tc.renaming {
			t.Errorf("%s: rename PATCH status=%d, want %d", name, code, tc.renaming)
		}
	}
}

// Verifies: SEC-RBAC-16.01, SEC-RBAC-16.02, PLAT-CLUS-04.01
func TestAuthorizeApiRegisteredClusterGetsNoRESTBypass(t *testing.T) {
	// No bindings: a registered spoke may not create gateways or read the user
	// inventory over REST, exactly like an allowlisted account.
	resolver := registeredSpokes()
	config := AuthzConfig{EnforceRBAC: true, ServiceAccounts: []string{hubSA}}
	if reached, code := serveREST(t, resolver, authorizationLookup{}, nil, config, http.MethodPost, "/api/hypershell/v1/gateways", "/api/hypershell/v1/gateways", spokeClaims()); reached || code != http.StatusForbidden {
		t.Fatalf("POST /gateways: reached=%v status=%d, want 403", reached, code)
	}
	if reached, code := serveREST(t, resolver, authorizationLookup{}, nil, config, http.MethodGet, "/api/hypershell/v1/users", "/api/hypershell/v1/users", spokeClaims()); reached || code != http.StatusForbidden {
		t.Fatalf("GET /users: reached=%v status=%d, want 403", reached, code)
	}

	// Registration stays JWT-role based and never consults the resolver.
	resolver.calls = 0
	claims := spokeClaims()
	claims["realm_access"] = map[string]interface{}{"roles": []interface{}{roleManagedClusterRegistrar}}
	if reached, _ := serveREST(t, resolver, authorizationLookup{}, nil, config, http.MethodPost, "/api/hypershell/v1/managed_clusters/registration", "/api/hypershell/v1/managed_clusters/registration", claims); !reached {
		t.Fatal("registration with managed-cluster-registrar did not reach the handler")
	}
	if reached, code := serveREST(t, resolver, authorizationLookup{}, nil, config, http.MethodPost, "/api/hypershell/v1/managed_clusters/registration", "/api/hypershell/v1/managed_clusters/registration", spokeClaims()); reached || code != http.StatusForbidden {
		t.Fatalf("registered cluster without registrar role: reached=%v status=%d, want 403", reached, code)
	}
	if resolver.calls != 0 {
		t.Fatalf("registration consulted the resolver %d times", resolver.calls)
	}
}

// REST self-deregistration: a registered control plane may delete its own
// ManagedCluster record and no other; other records need platform:admin, and
// gateway:creator (every signed-in user on the GitOps hubs) is not enough.
// Verifies: PLAT-CLUS-03.01, PLAT-CLUS-03.02, PLAT-CLUS-03.03
func TestAuthorizeApiManagedClusterDelete(t *testing.T) {
	const route = "/api/hypershell/v1/managed_clusters/{id}"
	config := AuthzConfig{EnforceRBAC: true, ServiceAccounts: []string{hubSA}}
	creator := authorizationLookup{bindings: []BindingSummary{creatorBinding}}
	admin := authorizationLookup{bindings: []BindingSummary{adminBinding}}
	human := jwt.MapClaims{"preferred_username": "human", "sub": "human-sub"}

	tests := []struct {
		name     string
		resolver RegisteredClusterResolver
		lookup   RoleBindingLookup
		claims   jwt.MapClaims
		id       string
		want     int
	}{
		{"spoke deletes its own record", registeredSpokes(), creator, spokeClaims(), "cluster-spoke3", http.StatusOK},
		{"spoke without bindings deletes its own record", registeredSpokes(), authorizationLookup{}, spokeClaims(), "cluster-spoke3", http.StatusOK},
		{"spoke deletes another record", registeredSpokes(), creator, spokeClaims(), "cluster-other", http.StatusForbidden},
		{"creator deletes a record", registeredSpokes(), creator, human, "cluster-spoke3", http.StatusForbidden},
		{"platform:admin deletes a record", registeredSpokes(), admin, human, "cluster-spoke3", http.StatusOK},
		{"lookup failure", &fakeResolver{err: errors.New("db down")}, creator, spokeClaims(), "cluster-spoke3", http.StatusServiceUnavailable},
		{"no resolver: admin only", nil, creator, spokeClaims(), "cluster-spoke3", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reached, code := serveREST(t, tt.resolver, tt.lookup, nil, config, http.MethodDelete, route, "/api/hypershell/v1/managed_clusters/"+tt.id, tt.claims)
			if code != tt.want || reached != (tt.want == http.StatusOK) {
				t.Fatalf("reached=%v status=%d, want %d", reached, code, tt.want)
			}
		})
	}
}

func TestAuthorizeApiManagedClusterWrites(t *testing.T) {
	config := AuthzConfig{EnforceRBAC: true}
	creator := authorizationLookup{bindings: []BindingSummary{creatorBinding}}
	admin := authorizationLookup{bindings: []BindingSummary{adminBinding}}
	human := jwt.MapClaims{"preferred_username": "human", "sub": "human-sub"}

	for _, tc := range []struct {
		method, route, path string
	}{
		{http.MethodPost, "/api/hypershell/v1/managed_clusters", "/api/hypershell/v1/managed_clusters"},
		{http.MethodPatch, "/api/hypershell/v1/managed_clusters/{id}", "/api/hypershell/v1/managed_clusters/c1"},
	} {
		if reached, code := serveREST(t, registeredSpokes(), creator, nil, config, tc.method, tc.route, tc.path, human); reached || code != http.StatusForbidden {
			t.Fatalf("creator %s %s: reached=%v status=%d, want 403", tc.method, tc.path, reached, code)
		}
		if reached, code := serveREST(t, registeredSpokes(), creator, nil, config, tc.method, tc.route, tc.path, spokeClaims()); reached || code != http.StatusForbidden {
			t.Fatalf("spoke %s %s: reached=%v status=%d, want 403", tc.method, tc.path, reached, code)
		}
		if reached, code := serveREST(t, registeredSpokes(), admin, nil, config, tc.method, tc.route, tc.path, human); !reached || code != http.StatusOK {
			t.Fatalf("admin %s %s: reached=%v status=%d, want 200", tc.method, tc.path, reached, code)
		}
	}
	// Reads stay open to gateway:creator.
	if reached, code := serveREST(t, registeredSpokes(), creator, nil, config, http.MethodGet, "/api/hypershell/v1/managed_clusters/{id}", "/api/hypershell/v1/managed_clusters/c1", human); !reached || code != http.StatusOK {
		t.Fatalf("creator GET: reached=%v status=%d", reached, code)
	}
}
