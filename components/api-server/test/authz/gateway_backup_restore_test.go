package authz_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// Gateway backup and restore authorization over the real HTTP, gRPC, and
// database stack with RBAC enforced (gateway-backup-restore.spec.md GTW-BKP-03,
// rbac-enforcement.spec.md SEC-RBAC-38).

// registerBackupSpoke registers a control plane whose cluster has a backup
// store, so restores may target it (GTW-BKP-04, GTW-BKP-09).
func registerBackupSpoke(t *testing.T, h *test.Helper, client *openapi.APIClient) spoke {
	t.Helper()
	suffix := strings.ToLower(api.NewID())
	subject := "cp-" + suffix
	p := newPrincipal(t, h, "service-account-cp-"+suffix, test.ControlPlaneClaims(subject))
	s := spoke{principal: p, subject: subject, name: "mc-" + suffix}
	capabilities := append(spokeCapabilities(s), backupcontract.CapabilityGatewayBackup)
	resp, httpResp, err := client.DefaultAPI.RegisterManagedCluster(s.rest).
		ManagedClusterRegistrationRequest(openapi.ManagedClusterRegistrationRequest{Name: s.name, Capabilities: capabilities}).Execute()
	Expect(err).NotTo(HaveOccurred(), "register %s: HTTP %d %s", s.name, statusOf(httpResp), test.APIErrorReason(err))
	s.clusterID = resp.ClusterId
	spokeRegionByCluster.Store(resp.ClusterId, spokeRegion(s.name))
	return s
}

type backupWorld struct {
	a, b       spoke
	owner      principal
	viewerless principal
	reader     principal
	admin      principal
	gatewayID  string
}

func newBackupWorld(t *testing.T, h *test.Helper, client *openapi.APIClient) *backupWorld {
	t.Helper()
	w := &backupWorld{
		a:          registerBackupSpoke(t, h, client),
		b:          registerBackupSpoke(t, h, client),
		owner:      newPrincipal(t, h, "owner-"+strings.ToLower(api.NewID()), realmRoles("gateway:creator")),
		viewerless: newPrincipal(t, h, "creator-"+strings.ToLower(api.NewID()), realmRoles("gateway:creator")),
		reader:     newPrincipal(t, h, "reader-"+strings.ToLower(api.NewID()), realmRoles("fleet:reader")),
		admin:      newPrincipal(t, h, "admin-"+strings.ToLower(api.NewID()), adminClaims()),
	}
	w.gatewayID = createGateway(t, client, w.owner, w.a.clusterID).GetId()
	return w
}

// adminSubject is the JWT sub of the platform:admin principal, recorded as
// created_by.
const adminSubject = "0b8f2b8e-backup-admin-subject"

func adminClaims() jwt.MapClaims {
	claims := realmRoles("platform:admin")
	claims["sub"] = adminSubject
	return claims
}

func createBackupAs(client *openapi.APIClient, p principal, gatewayID string) (*openapi.GatewayBackup, int, error) {
	backup, resp, err := client.DefaultAPI.CreateGatewayBackup(p.rest).GatewayBackup(openapi.GatewayBackup{GatewayId: gatewayID}).Execute()
	return backup, statusOf(resp), err
}

// Verifies: GTW-BKP-03.01, SEC-RBAC-38.01, PLAT-DATA-37.01
func TestRESTGatewayBackupAndRestoreArePlatformAdminOnly(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	w := newBackupWorld(t, h, client)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// The gateway's owner, a creator, and a fleet reader cannot create a backup.
	for _, p := range []principal{w.owner, w.viewerless, w.reader} {
		_, code, err := createBackupAs(client, p, w.gatewayID)
		Expect(code).To(Equal(http.StatusForbidden), "%s created a backup: %v", p.name, err)
	}
	backup, code, err := createBackupAs(client, w.admin, w.gatewayID)
	Expect(code).To(Equal(http.StatusCreated), "admin backup: %s", test.APIErrorReason(err))
	Expect(backup.GetCreatedBy()).To(Equal(adminSubject), "created_by is the caller's subject")

	for _, p := range []principal{w.owner, w.reader} {
		_, resp, _ := client.DefaultAPI.ListGatewayBackups(p.rest).Execute()
		Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "%s listed backups", p.name)
		_, resp, _ = client.DefaultAPI.GetGatewayBackup(p.rest, backup.GetId()).Execute()
		Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "%s read a backup", p.name)
		resp, _ = client.DefaultAPI.DeleteGatewayBackup(p.rest, backup.GetId()).Execute()
		Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "%s deleted a backup", p.name)
		_, resp, _ = client.DefaultAPI.ListGatewayRestores(p.rest).Execute()
		Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "%s listed restores", p.name)
	}
	// A control-plane identity cannot author backups or restores either.
	_, code, _ = createBackupAs(client, w.a.principal, w.gatewayID)
	Expect(code).To(Equal(http.StatusForbidden))

	// The control plane runs the backup; the owner deletes the gateway and its
	// control plane finalizes the deletion.
	cpA := pb.NewGatewayBackupServiceClient(w.a.conn)
	for _, phase := range []string{"Running", "Succeeded"} {
		_, err = cpA.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backup.GetId(), Phase: phase})
		Expect(err).NotTo(HaveOccurred())
	}
	_, err = pb.NewGatewayServiceClient(w.owner.conn).DeleteGateway(ctx, &pb.DeleteGatewayRequest{Id: w.gatewayID})
	Expect(err).NotTo(HaveOccurred())
	_, err = pb.NewGatewayServiceClient(w.a.conn).FinalizeGatewayDeletion(ctx, &pb.FinalizeGatewayDeletionRequest{Id: w.gatewayID})
	Expect(err).NotTo(HaveOccurred())

	// The backup stays readable by platform:admin after its gateway is gone.
	got, resp, err := client.DefaultAPI.GetGatewayBackup(w.admin.rest, backup.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "admin read after deletion: HTTP %d", statusOf(resp))
	Expect(got.GetPhase()).To(Equal("Succeeded"))

	body := openapi.GatewayRestore{BackupId: backup.GetId(), TargetCluster: strPtr(w.b.name)}
	_, resp, _ = client.DefaultAPI.CreateGatewayRestore(w.owner.rest).GatewayRestore(body).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "owner created a restore")
	restore, resp, err := client.DefaultAPI.CreateGatewayRestore(w.admin.rest).GatewayRestore(body).Execute()
	Expect(err).NotTo(HaveOccurred(), "admin restore: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	Expect(restore.GetClusterId()).To(Equal(w.b.clusterID))
	Expect(restore.GetCreatedBy()).To(Equal(adminSubject))

	rebuild := openapi.GatewayRebuildSandboxesRequest{All: openapi.PtrBool(true)}
	_, resp, _ = client.DefaultAPI.RebuildGatewayRestoreSandboxes(w.owner.rest, restore.GetId()).GatewayRebuildSandboxesRequest(rebuild).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "owner requested a rebuild")
	_, resp, _ = client.DefaultAPI.RebuildGatewayRestoreSandboxes(w.admin.rest, restore.GetId()).GatewayRebuildSandboxesRequest(rebuild).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict), "admin passes authorization; the pending restore refuses")
	resp, _ = client.DefaultAPI.DeleteGatewayRestore(w.owner.rest, restore.GetId()).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusForbidden), "owner deleted a restore")
}

// Verifies: GTW-BKP-03.02, SEC-RBAC-38.02, SEC-RBAC-38.03
func TestGRPCGatewayBackupAndRestoreAreScopedToTheControlPlanesCluster(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	h.StartControllersServer()
	w := newBackupWorld(t, h, client)
	gatewayOnB := createGateway(t, client, w.owner, w.b.clusterID).GetId()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	backupA, code, err := createBackupAs(client, w.admin, w.gatewayID)
	Expect(code).To(Equal(http.StatusCreated), test.APIErrorReason(err))
	backupB, code, err := createBackupAs(client, w.admin, gatewayOnB)
	Expect(code).To(Equal(http.StatusCreated), test.APIErrorReason(err))
	Expect(backupA.GetClusterId()).To(Equal(w.a.clusterID))

	cpA := pb.NewGatewayBackupServiceClient(w.a.conn)
	cpB := pb.NewGatewayBackupServiceClient(w.b.conn)

	// List and watch need the caller's own cluster_id.
	_, err = cpA.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{})
	Expect(grpcCode(err)).To(Equal(codes.InvalidArgument), "list without cluster_id: %v", err)
	_, err = cpA.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{ClusterId: &w.b.clusterID})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied), "list of another cluster: %v", err)
	own, err := cpA.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{ClusterId: &w.a.clusterID})
	Expect(err).NotTo(HaveOccurred())
	Expect(own.GetItems()).To(HaveLen(1))
	Expect(own.GetItems()[0].GetMetadata().GetId()).To(Equal(backupA.GetId()))

	foreignWatch, err := cpA.WatchGatewayBackups(ctx, &pb.WatchGatewayBackupsRequest{ClusterId: &w.b.clusterID})
	Expect(err).NotTo(HaveOccurred())
	_, err = foreignWatch.Recv()
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied), "watch of another cluster: %v", err)

	watch, err := cpA.WatchGatewayBackups(ctx, &pb.WatchGatewayBackupsRequest{ClusterId: &w.a.clusterID})
	Expect(err).NotTo(HaveOccurred())
	_, err = watch.Header()
	Expect(err).NotTo(HaveOccurred())

	// Reads and writes of another cluster's backup are refused.
	_, err = cpA.GetGatewayBackup(ctx, &pb.GetGatewayBackupRequest{Id: backupB.GetId()})
	Expect(grpcCode(err)).To(Equal(codes.NotFound))
	_, err = cpA.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backupB.GetId(), Phase: "Running"})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))
	_, err = cpB.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backupB.GetId(), Phase: "Running"})
	Expect(err).NotTo(HaveOccurred())
	_, err = cpA.GetGatewayBackupSnapshot(ctx, &pb.GetGatewayBackupSnapshotRequest{BackupId: backupB.GetId()})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))

	// The watch of cluster A sees A's backup only.
	_, err = cpA.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backupA.GetId(), Phase: "Running"})
	Expect(err).NotTo(HaveOccurred())
	event, err := watch.Recv()
	Expect(err).NotTo(HaveOccurred())
	Expect(event.GetGatewayBackup().GetClusterId()).To(Equal(w.a.clusterID))
	Expect(event.GetResourceId()).To(Equal(backupA.GetId()))

	snapshot, err := cpA.GetGatewayBackupSnapshot(ctx, &pb.GetGatewayBackupSnapshotRequest{BackupId: backupA.GetId()})
	Expect(err).NotTo(HaveOccurred())
	_, err = cpA.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backupA.GetId(), Phase: "Succeeded"})
	Expect(err).NotTo(HaveOccurred())

	// User gRPC: admin reads, owner does not, nobody but the control plane writes.
	_, err = pb.NewGatewayBackupServiceClient(w.admin.conn).GetGatewayBackup(ctx, &pb.GetGatewayBackupRequest{Id: backupA.GetId()})
	Expect(err).NotTo(HaveOccurred())
	_, err = pb.NewGatewayBackupServiceClient(w.owner.conn).GetGatewayBackup(ctx, &pb.GetGatewayBackupRequest{Id: backupA.GetId()})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))
	_, err = pb.NewGatewayBackupServiceClient(w.admin.conn).UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backupA.GetId(), Phase: "Failed"})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))

	// Restore A's gateway onto cluster B.
	_, err = pb.NewGatewayServiceClient(w.owner.conn).DeleteGateway(ctx, &pb.DeleteGatewayRequest{Id: w.gatewayID})
	Expect(err).NotTo(HaveOccurred())
	_, err = pb.NewGatewayServiceClient(w.a.conn).FinalizeGatewayDeletion(ctx, &pb.FinalizeGatewayDeletionRequest{Id: w.gatewayID})
	Expect(err).NotTo(HaveOccurred())
	restore, resp, err := client.DefaultAPI.CreateGatewayRestore(w.admin.rest).
		GatewayRestore(openapi.GatewayRestore{BackupId: backupA.GetId(), TargetCluster: strPtr(w.b.name)}).Execute()
	Expect(err).NotTo(HaveOccurred(), "admin restore: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	rsA := pb.NewGatewayRestoreServiceClient(w.a.conn)
	rsB := pb.NewGatewayRestoreServiceClient(w.b.conn)
	reactivate := &pb.ReactivateGatewayRequest{
		RestoreId: restore.GetId(), RecordJson: snapshot.GetRecordJson(),
		RoleBindingsJson: snapshot.GetRoleBindingsJson(), ServiceAccountsJson: snapshot.GetServiceAccountsJson(),
	}

	// Cluster A is not the destination: it can neither see nor drive the restore.
	_, err = rsA.GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: restore.GetId()})
	Expect(grpcCode(err)).To(Equal(codes.NotFound))
	_, err = rsA.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: restore.GetId(), Phase: "Restoring"})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))
	_, err = rsA.ListGatewayRestores(ctx, &pb.ListGatewayRestoresRequest{ClusterId: &w.b.clusterID})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))

	// The destination may reactivate only while the restore is Restoring.
	_, err = rsB.ReactivateGateway(ctx, reactivate)
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied), "reactivate a pending restore: %v", err)
	for _, phase := range []string{"Verifying", "Restoring"} {
		_, err = rsB.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: restore.GetId(), Phase: phase})
		Expect(err).NotTo(HaveOccurred())
	}
	_, err = rsA.ReactivateGateway(ctx, reactivate)
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied), "a foreign control plane reactivated the gateway: %v", err)
	_, err = pb.NewGatewayRestoreServiceClient(w.admin.conn).ReactivateGateway(ctx, reactivate)
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied), "a user reactivated the gateway: %v", err)
	// The destination cannot grant a platform role through the restore: a
	// role-bindings item that adds a platform:admin binding is refused, and the
	// gateway stays deleted (SEC-RBAC-38).
	roleList, _, err := client.DefaultAPI.ListRoles(w.admin.rest).Search("name = 'platform:admin'").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(roleList.GetItems()).To(HaveLen(1))
	var bindings []map[string]any
	Expect(json.Unmarshal([]byte(snapshot.GetRoleBindingsJson()), &bindings)).To(Succeed())
	Expect(bindings).NotTo(BeEmpty())
	bindings = append(bindings, map[string]any{
		"id": api.NewID(), "role_id": roleList.GetItems()[0].GetId(), "scope": "gateway",
		"user_id": bindings[0]["user_id"], "gateway_id": w.gatewayID,
	})
	escalation, err := json.Marshal(bindings)
	Expect(err).NotTo(HaveOccurred())
	_, err = rsB.ReactivateGateway(ctx, &pb.ReactivateGatewayRequest{
		RestoreId: restore.GetId(), RecordJson: snapshot.GetRecordJson(),
		RoleBindingsJson: string(escalation), ServiceAccountsJson: snapshot.GetServiceAccountsJson(),
	})
	Expect(grpcCode(err)).To(Equal(codes.InvalidArgument), "a platform:admin binding was restored: %v", err)
	_, err = pb.NewGatewayServiceClient(w.owner.conn).GetGateway(ctx, &pb.GetGatewayRequest{Id: w.gatewayID})
	Expect(err).To(HaveOccurred(), "the refused reactivation made the gateway live")

	reactivated, err := rsB.ReactivateGateway(ctx, reactivate)
	Expect(err).NotTo(HaveOccurred())
	Expect(reactivated.GetGatewayId()).To(Equal(w.gatewayID))

	// The owner holds no platform role after the restore.
	_, ownerCode, _ := createBackupAs(client, w.owner, w.gatewayID)
	Expect(ownerCode).To(Equal(http.StatusForbidden), "the restored owner can create backups")

	// The owner binding came back with the gateway, so the owner reads it again,
	// now on cluster B.
	gw, err := pb.NewGatewayServiceClient(w.owner.conn).GetGateway(ctx, &pb.GetGatewayRequest{Id: w.gatewayID})
	Expect(err).NotTo(HaveOccurred())
	Expect(gw.GetGateway().GetClusterId()).To(Equal(w.b.clusterID))

	// Users: admin reads restores over gRPC, the owner does not.
	_, err = pb.NewGatewayRestoreServiceClient(w.admin.conn).GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: restore.GetId()})
	Expect(err).NotTo(HaveOccurred())
	_, err = pb.NewGatewayRestoreServiceClient(w.owner.conn).GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: restore.GetId()})
	Expect(grpcCode(err)).To(Equal(codes.PermissionDenied))
}
