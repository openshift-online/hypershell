package gatewayBackups_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

type bearer struct{ token string }

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + b.token}, nil
}
func (bearer) RequireTransportSecurity() bool { return false }

func statusOf(resp *http.Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

func short() string { return strings.ToLower(api.NewID())[:10] }

// newGateway stores a gateway on a newly registered cluster (or unplaced when
// placed is false) with an owner binding, and returns its id and cluster.
func newGateway(t *testing.T, placed bool) (string, string) {
	t.Helper()
	ctx := context.Background()
	services := &environments.Environment().Services
	clusterID := ""
	if placed {
		suffix := strings.ToLower(api.NewID())
		c, _, svcErr := managedClusters.Service(services).Register(ctx, "mc-"+suffix, []string{"provider/ibm", backupcontract.CapabilityGatewayBackup}, "cp-"+suffix, nil)
		Expect(svcErr).To(BeNil())
		clusterID = c.ID
	}
	placement, mode := `{"selector":["provider/ibm"]}`, "managed"
	gw, err := gateways.NewGatewayDao(&environments.Environment().Database.SessionFactory).Create(ctx, &gateways.Gateway{
		Name: "gw-" + short(), ClusterId: clusterID, Placement: &placement, WorkspaceMode: &mode,
	})
	Expect(err).NotTo(HaveOccurred())
	userID, svcErr := users.Service(services).UpsertByUsername(ctx, "owner-"+short(), nil, nil)
	Expect(svcErr).NotTo(HaveOccurred())
	Expect(roleBindings.Service(services).CreateGatewayOwnerBinding(ctx, userID, gw.ID)).To(Succeed())
	return gw.ID, clusterID
}

func backupClient(t *testing.T, h *test.Helper) pb.GatewayBackupServiceClient {
	t.Helper()
	token := h.CreateJWTStringWithClaims(h.NewRandAccount(), nil)
	conn, err := grpc.NewClient(h.GRPCAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(bearer{token: token}))
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() { _ = conn.Close() })
	return pb.NewGatewayBackupServiceClient(conn)
}

// Verifies: GTW-BKP-01.01
func TestGatewayBackupCRUD(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	gatewayID, clusterID := newGateway(t, true)

	created, resp, err := client.DefaultAPI.CreateGatewayBackup(ctx).GatewayBackup(openapi.GatewayBackup{GatewayId: gatewayID}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(created.GetPhase()).To(Equal(gatewayBackups.PhasePending))
	Expect(created.GetClusterId()).To(Equal(clusterID))
	Expect(created.GetGatewayName()).NotTo(BeEmpty())
	Expect(created.GetKind()).To(Equal("GatewayBackup"))

	got, resp, err := client.DefaultAPI.GetGatewayBackup(ctx, created.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "get: HTTP %d", statusOf(resp))
	Expect(got.GetGatewayId()).To(Equal(gatewayID))

	list, _, err := client.DefaultAPI.ListGatewayBackups(ctx).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(1))

	resp, err = client.DefaultAPI.DeleteGatewayBackup(ctx, created.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))
	_, resp, _ = client.DefaultAPI.GetGatewayBackup(ctx, created.GetId()).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusNotFound))
}

// Verifies: GTW-BKP-01.02
func TestGatewayBackupOfUnplacedOrDeletedGatewayIsRejected(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())

	unplaced, _ := newGateway(t, false)
	_, resp, err := client.DefaultAPI.CreateGatewayBackup(ctx).GatewayBackup(openapi.GatewayBackup{GatewayId: unplaced}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest))
	Expect(test.APIErrorReason(err)).To(ContainSubstring("not placed"))

	deleted, _ := newGateway(t, true)
	Expect(gateways.Service(&environments.Environment().Services).Delete(context.Background(), deleted)).To(BeNil())
	_, resp, err = client.DefaultAPI.CreateGatewayBackup(ctx).GatewayBackup(openapi.GatewayBackup{GatewayId: deleted}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest))
	Expect(test.APIErrorReason(err)).To(ContainSubstring("is deleted"))

	_, resp, err = client.DefaultAPI.CreateGatewayBackup(ctx).GatewayBackup(openapi.GatewayBackup{GatewayId: "no-such-gateway"}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest))
	Expect(test.APIErrorReason(err)).To(ContainSubstring("does not exist"))

	list, _, err := client.DefaultAPI.ListGatewayBackups(ctx).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(BeEmpty())
}

func TestGatewayBackupStatusAndSnapshotOverGRPC(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	gatewayID, clusterID := newGateway(t, true)
	backup, svcErr := gatewayBackups.Service(&environments.Environment().Services).Create(context.Background(), gatewayID)
	Expect(svcErr).To(BeNil())
	bc := backupClient(t, h)
	ctx := context.Background()

	// The snapshot is served only while the backup is Running.
	_, err := bc.GetGatewayBackupSnapshot(ctx, &pb.GetGatewayBackupSnapshotRequest{BackupId: backup.ID})
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition), "snapshot of a pending backup: %v", err)

	_, err = bc.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backup.ID, Phase: "Exploded"})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument))
	_, err = bc.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backup.ID, Phase: gatewayBackups.PhaseRunning})
	Expect(err).NotTo(HaveOccurred())

	snapshot, err := bc.GetGatewayBackupSnapshot(ctx, &pb.GetGatewayBackupSnapshotRequest{BackupId: backup.ID})
	Expect(err).NotTo(HaveOccurred())
	var record map[string]any
	Expect(json.Unmarshal([]byte(snapshot.GetRecordJson()), &record)).To(Succeed())
	Expect(record["id"]).To(Equal(gatewayID))
	Expect(record["placement"]).To(Equal(map[string]any{"selector": []any{"provider/ibm"}}), "jsonb columns are nested JSON")
	var bindings []map[string]any
	Expect(json.Unmarshal([]byte(snapshot.GetRoleBindingsJson()), &bindings)).To(Succeed())
	Expect(bindings).To(HaveLen(1))
	Expect(bindings[0]["gateway_id"]).To(Equal(gatewayID))
	Expect(snapshot.GetServiceAccountsJson()).To(Equal("[]"))

	manifest := `{"format_version":3,"deployed_bundle":"b1","openshell_migration":9,"object_prefix":"gateways/x/y","items":[{"name":"record","type":"json","size":10,"sha256":"aa","ciphertext_size":38,"ciphertext_sha256":"bb"}]}`
	updated, err := bc.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backup.ID, Phase: gatewayBackups.PhaseSucceeded, ManifestJson: &manifest})
	Expect(err).NotTo(HaveOccurred())
	Expect(updated.GetGatewayBackup().GetPhase()).To(Equal(gatewayBackups.PhaseSucceeded))
	Expect(updated.GetGatewayBackup().GetManifestJson()).To(MatchJSON(manifest))

	// A finished backup is frozen: the API server refuses any further phase,
	// naming both phases.
	_, err = bc.UpdateGatewayBackupStatus(ctx, &pb.UpdateGatewayBackupStatusRequest{Id: backup.ID, Phase: gatewayBackups.PhaseRunning})
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition), "Succeeded to Running: %v", err)
	Expect(status.Convert(err).Message()).To(And(ContainSubstring("Succeeded"), ContainSubstring("Running")))

	list, err := bc.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{ClusterId: &clusterID})
	Expect(err).NotTo(HaveOccurred())
	Expect(list.GetItems()).To(HaveLen(1))
	other := "some-other-cluster"
	list, err = bc.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{ClusterId: &other})
	Expect(err).NotTo(HaveOccurred())
	Expect(list.GetItems()).To(BeEmpty())
}

// Verifies: GTW-BKP-15.02
// A control plane lists its cluster's deleted backups after a restart, so it
// still deletes their objects (GTW-BKP-15). deleted_only returns only the
// soft-deleted records of the requested cluster; the default list never does.
func TestListDeletedGatewayBackupsOverGRPC(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	svc := gatewayBackups.Service(&environments.Environment().Services)
	ctx := context.Background()
	gatewayID, clusterID := newGateway(t, true)
	kept, svcErr := svc.Create(ctx, gatewayID)
	Expect(svcErr).To(BeNil())
	gone, svcErr := svc.Create(ctx, gatewayID)
	Expect(svcErr).To(BeNil())
	Expect(svc.Delete(ctx, gone.ID)).To(BeNil())
	otherGateway, _ := newGateway(t, true)
	otherGone, svcErr := svc.Create(ctx, otherGateway)
	Expect(svcErr).To(BeNil())
	Expect(svc.Delete(ctx, otherGone.ID)).To(BeNil())
	bc := backupClient(t, h)

	deleted, err := bc.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{ClusterId: &clusterID, DeletedOnly: true})
	Expect(err).NotTo(HaveOccurred())
	Expect(deleted.GetItems()).To(HaveLen(1))
	Expect(deleted.GetItems()[0].GetMetadata().GetId()).To(Equal(gone.ID))
	Expect(deleted.GetItems()[0].GetGatewayId()).To(Equal(gatewayID))
	Expect(deleted.GetMetadata().GetTotal()).To(BeEquivalentTo(1))

	live, err := bc.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{ClusterId: &clusterID})
	Expect(err).NotTo(HaveOccurred())
	Expect(live.GetItems()).To(HaveLen(1))
	Expect(live.GetItems()[0].GetMetadata().GetId()).To(Equal(kept.ID))
}
