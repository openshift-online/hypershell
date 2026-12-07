package rbac

import (
	"context"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// Gateway backup and restore authorization (rbac-enforcement.spec.md
// SEC-RBAC-38). These unit tests pin the decision tables; the DB-backed
// counterparts run in test/authz.

// Verifies: SEC-RBAC-38.01
func TestRESTGatewayBackupsAndRestoresArePlatformAdminOnly(t *testing.T) {
	gw := "gw-1"
	admin := []BindingSummary{{RoleName: "platform:admin", Scope: "global"}}
	others := map[string][]BindingSummary{
		"gateway:creator": {{RoleName: "gateway:creator", Scope: "global"}},
		"fleet:reader":    {{RoleName: "fleet:reader", Scope: "global"}},
		"gateway:owner":   {{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &gw}},
		"gateway:admin":   {{RoleName: "gateway:admin", Scope: "gateway", GatewayID: &gw}},
		"none":            nil,
	}
	methods := []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodPatch}
	for _, resource := range []string{"gateway_backups", "gateway_restores"} {
		for _, method := range methods {
			for _, id := range []string{"", "rec-1"} {
				if !isAuthorized(method, resource, id, "", admin, nil, false) {
					t.Errorf("platform:admin %s %s/%s should be allowed", method, resource, id)
				}
				for name, bindings := range others {
					if isAuthorized(method, resource, id, "", bindings, nil, false) {
						t.Errorf("%s %s %s/%s should be denied", name, method, resource, id)
					}
				}
			}
		}
	}
}

// Verifies: SEC-RBAC-38.01
func TestRESTGatewayBackupsAndRestoresDenyWith403ByID(t *testing.T) {
	for _, resource := range []string{"gateway_backups", "gateway_restores"} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodPatch} {
			for _, id := range []string{"", "rec-1"} {
				if hideDeniedExistence(method, resource, id) {
					t.Errorf("denied %s %s/%s should answer 403, not 404", method, resource, id)
				}
			}
		}
	}
	if !hideDeniedExistence(http.MethodGet, "gateways", "gw-1") {
		t.Error("denied GET gateways/{id} should still answer 404")
	}
}

func TestRESTRebuildSandboxesPathResolvesToGatewayRestores(t *testing.T) {
	resource, id := extractResourceInfoFromPath("/api/hypershell/v1/gateway_restores/rs-1/rebuild_sandboxes")
	if resource != "gateway_restores" || id != "rs-1" {
		t.Fatalf("rebuild_sandboxes resolved to %q/%q, want gateway_restores/rs-1", resource, id)
	}
}

func TestUserGRPCGatewayBackupsAndRestores(t *testing.T) {
	gw := "gw-1"
	admin := []BindingSummary{{RoleName: "platform:admin", Scope: "global"}}
	owner := []BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &gw}}
	reads := []string{
		"/hypershell.v1.GatewayBackupService/GetGatewayBackup",
		"/hypershell.v1.GatewayBackupService/ListGatewayBackups",
		"/hypershell.v1.GatewayBackupService/WatchGatewayBackups",
		"/hypershell.v1.GatewayRestoreService/GetGatewayRestore",
		"/hypershell.v1.GatewayRestoreService/ListGatewayRestores",
		"/hypershell.v1.GatewayRestoreService/WatchGatewayRestores",
	}
	for _, m := range reads {
		if err := authorizeUserGRPC(m, nil, admin); err != nil {
			t.Errorf("platform:admin read %s should be allowed; got %v", m, err)
		}
		if code := codeOf(authorizeUserGRPC(m, nil, owner)); code != codes.PermissionDenied {
			t.Errorf("gateway owner read %s should be denied; got %v", m, code)
		}
	}
	writes := []string{
		"/hypershell.v1.GatewayBackupService/UpdateGatewayBackupStatus",
		"/hypershell.v1.GatewayBackupService/GetGatewayBackupSnapshot",
		"/hypershell.v1.GatewayRestoreService/UpdateGatewayRestoreStatus",
		"/hypershell.v1.GatewayRestoreService/ReactivateGateway",
		"/hypershell.v1.GatewayRestoreService/RestoreServiceAccountClients",
		"/hypershell.v1.GatewayRestoreService/CompleteRestoredServiceAccounts",
	}
	for _, m := range writes {
		if code := codeOf(authorizeUserGRPC(m, nil, admin)); code != codes.PermissionDenied {
			t.Errorf("platform:admin %s should be denied (control plane only); got %v", m, code)
		}
	}
}

// Verifies: SEC-RBAC-38.02
func TestControlPlaneGRPCGatewayRestoresAreOwnClusterAndPhaseScoped(t *testing.T) {
	ctx := context.Background()
	const cluster = "cluster-spoke3"
	gw := fakeGateways{}
	call := func(method string, req interface{}) codes.Code {
		return codeOf(authorizeControlPlaneGRPC(ctx, cluster, "/hypershell.v1.GatewayRestoreService/"+method, req, gw, nil))
	}
	cases := []struct {
		method string
		req    interface{}
		want   codes.Code
	}{
		{"GetGatewayRestore", &pb.GetGatewayRestoreRequest{Id: "rs-own"}, codes.OK},
		{"GetGatewayRestore", &pb.GetGatewayRestoreRequest{Id: "rs-foreign"}, codes.NotFound},
		{"UpdateGatewayRestoreStatus", &pb.UpdateGatewayRestoreStatusRequest{Id: "rs-own-pending"}, codes.OK},
		{"UpdateGatewayRestoreStatus", &pb.UpdateGatewayRestoreStatusRequest{Id: "rs-foreign"}, codes.PermissionDenied},
		{"ReactivateGateway", &pb.ReactivateGatewayRequest{RestoreId: "rs-own"}, codes.OK},
		{"ReactivateGateway", &pb.ReactivateGatewayRequest{RestoreId: "rs-own-pending"}, codes.PermissionDenied},
		{"ReactivateGateway", &pb.ReactivateGatewayRequest{RestoreId: "rs-foreign"}, codes.PermissionDenied},
		{"ReactivateGateway", &pb.ReactivateGatewayRequest{RestoreId: "rs-unknown"}, codes.PermissionDenied},
		{"RestoreServiceAccountClients", &pb.RestoreServiceAccountClientsRequest{RestoreId: "rs-own"}, codes.OK},
		{"RestoreServiceAccountClients", &pb.RestoreServiceAccountClientsRequest{RestoreId: "rs-foreign"}, codes.PermissionDenied},
		{"CompleteRestoredServiceAccounts", &pb.CompleteRestoredServiceAccountsRequest{RestoreId: "rs-own"}, codes.OK},
		{"CompleteRestoredServiceAccounts", &pb.CompleteRestoredServiceAccountsRequest{RestoreId: "rs-own-pending"}, codes.PermissionDenied},
		{"CreateGatewayRestore", nil, codes.PermissionDenied},
		{"DeleteGatewayRestore", nil, codes.PermissionDenied},
		{"ListGatewayRestores", &pb.ListGatewayRestoresRequest{}, codes.OK},
	}
	for _, c := range cases {
		if got := call(c.method, c.req); got != c.want {
			t.Errorf("%s(%v) = %v, want %v", c.method, c.req, got, c.want)
		}
	}
}

func TestControlPlaneGRPCGatewayBackupsAreOwnClusterScoped(t *testing.T) {
	ctx := context.Background()
	const cluster = "cluster-spoke3"
	gw := fakeGateways{}
	call := func(method string, req interface{}) codes.Code {
		return codeOf(authorizeControlPlaneGRPC(ctx, cluster, "/hypershell.v1.GatewayBackupService/"+method, req, gw, nil))
	}
	cases := []struct {
		method string
		req    interface{}
		want   codes.Code
	}{
		{"GetGatewayBackup", &pb.GetGatewayBackupRequest{Id: "bk-own"}, codes.OK},
		{"GetGatewayBackup", &pb.GetGatewayBackupRequest{Id: "bk-foreign"}, codes.NotFound},
		{"UpdateGatewayBackupStatus", &pb.UpdateGatewayBackupStatusRequest{Id: "bk-own-done"}, codes.OK},
		{"UpdateGatewayBackupStatus", &pb.UpdateGatewayBackupStatusRequest{Id: "bk-foreign"}, codes.PermissionDenied},
		{"GetGatewayBackupSnapshot", &pb.GetGatewayBackupSnapshotRequest{BackupId: "bk-own"}, codes.OK},
		{"GetGatewayBackupSnapshot", &pb.GetGatewayBackupSnapshotRequest{BackupId: "bk-own-done"}, codes.PermissionDenied},
		{"GetGatewayBackupSnapshot", &pb.GetGatewayBackupSnapshotRequest{BackupId: "bk-foreign"}, codes.PermissionDenied},
		{"CreateGatewayBackup", nil, codes.PermissionDenied},
	}
	for _, c := range cases {
		if got := call(c.method, c.req); got != c.want {
			t.Errorf("%s(%v) = %v, want %v", c.method, c.req, got, c.want)
		}
	}
}

// Verifies: GTW-BKP-03.02
func TestClusterBindingCoversBackupAndRestoreWatches(t *testing.T) {
	for _, m := range []string{
		watchGatewayBackupsMethod, listGatewayBackupsMethod,
		watchGatewayRestoresMethod, listGatewayRestoresMethod,
	} {
		if !isClusterBoundMethod(m) {
			t.Errorf("%s must be cluster-bound", m)
		}
	}
	if err := checkRequestCluster(&pb.WatchGatewayRestoresRequest{}, "c1"); codeOf(err) != codes.InvalidArgument {
		t.Errorf("missing cluster_id should be InvalidArgument; got %v", err)
	}
	other := "c2"
	if err := checkRequestCluster(&pb.ListGatewayBackupsRequest{ClusterId: &other}, "c1"); codeOf(err) != codes.PermissionDenied {
		t.Errorf("foreign cluster_id should be PermissionDenied; got %v", err)
	}
	own := "c1"
	if err := checkRequestCluster(&pb.WatchGatewayBackupsRequest{ClusterId: &own}, "c1"); err != nil {
		t.Errorf("own cluster_id should pass; got %v", err)
	}
}
