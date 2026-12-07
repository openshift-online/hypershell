package gatewayRestores_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/workspaceMemberships"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// createRestore records a restore of the fixture's backup onto cluster target.
func createRestore(f *restoreFixture, target cluster) *gatewayRestores.GatewayRestore {
	name := target.name
	restore, svcErr := gatewayRestores.Service(envServices()).Create(context.Background(), gatewayRestores.CreateInput{
		BackupID: f.backupID, TargetCluster: &name,
	})
	Expect(svcErr).To(BeNil())
	return restore
}

func reactivateRequest(f *restoreFixture, restoreID string) *pb.ReactivateGatewayRequest {
	return &pb.ReactivateGatewayRequest{
		RestoreId:           restoreID,
		RecordJson:          f.snapshot.Record,
		RoleBindingsJson:    f.snapshot.RoleBindings,
		ServiceAccountsJson: f.snapshot.ServiceAccounts,
	}
}

func accountRow(gatewayID, id string) *serviceAccounts.OpenShellGatewayServiceAccount {
	var account serviceAccounts.OpenShellGatewayServiceAccount
	Expect(session().Where("gateway_id = ? AND id = ?", gatewayID, id).Take(&account).Error).NotTo(HaveOccurred())
	return &account
}

func eventCount(source, sourceID, eventType string) int64 {
	var n int64
	Expect(session().Table("events").Where("source = ? AND source_id = ? AND event_type = ?", source, sourceID, eventType).
		Count(&n).Error).NotTo(HaveOccurred())
	return n
}

// Verifies: GTW-BKP-11.02, SEC-RBAC-38.03
// The API half of a restore onto another cluster of the hub: the gateway is
// live on cluster B under its original ID and namespace, with its bindings and
// service accounts back, in one transaction.
func TestReactivateGatewayRestoresTheGatewayInOneTransaction(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	f := newRestoreFixture(t, true)
	restore := createRestore(f, f.b)
	rc := restoreClient(t, h)
	ctx := context.Background()
	before, svcErr := gateways.Service(envServices()).GetUnscoped(ctx, f.gatewayID)
	Expect(svcErr).To(BeNil())
	Expect(before.DeletedAt.Valid).To(BeTrue())
	Expect(before.DeletionFinalizedAt).NotTo(BeNil())

	// Only a Restoring restore reactivates.
	_, err := rc.ReactivateGateway(ctx, reactivateRequest(f, restore.ID))
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition), "pending restore: %v", err)
	setPhase(rc, restore.ID, gatewayRestores.PhaseRestoring)

	// A record set that names another gateway's binding or client is rejected
	// and changes nothing.
	var bindings []map[string]any
	Expect(json.Unmarshal([]byte(f.snapshot.RoleBindings), &bindings)).To(Succeed())
	Expect(bindings).To(HaveLen(1))
	bindings[0]["gateway_id"] = "gw-somebody-else"
	tampered, _ := json.Marshal(bindings)
	bad := reactivateRequest(f, restore.ID)
	bad.RoleBindingsJson = string(tampered)
	_, err = rc.ReactivateGateway(ctx, bad)
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "tampered bindings: %v", err)
	var accounts []map[string]any
	Expect(json.Unmarshal([]byte(f.snapshot.ServiceAccounts), &accounts)).To(Succeed())
	Expect(accounts).To(HaveLen(2))
	accounts[0]["keycloak_client_id"] = "hs-sa-another-gateway-x"
	tampered, _ = json.Marshal(accounts)
	bad = reactivateRequest(f, restore.ID)
	bad.ServiceAccountsJson = string(tampered)
	_, err = rc.ReactivateGateway(ctx, bad)
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "tampered accounts: %v", err)
	// A controller cannot grant a platform role through the restore: a binding
	// of platform:admin, as a new row or as the owner binding's role, is
	// refused and writes nothing (SEC-RBAC-38).
	var adminRoleID string
	Expect(session().Raw(`SELECT id FROM roles WHERE name = 'platform:admin' AND deleted_at IS NULL`).
		Scan(&adminRoleID).Error).NotTo(HaveOccurred())
	Expect(adminRoleID).NotTo(BeEmpty())
	var original []map[string]any
	Expect(json.Unmarshal([]byte(f.snapshot.RoleBindings), &original)).To(Succeed())
	injectedID := "rb-injected-" + f.gatewayID
	escalation := append(append([]map[string]any{}, original...), map[string]any{
		"id": injectedID, "role_id": adminRoleID, "scope": "gateway",
		"user_id": f.ownerUserID, "gateway_id": f.gatewayID,
	})
	tampered, _ = json.Marshal(escalation)
	bad = reactivateRequest(f, restore.ID)
	bad.RoleBindingsJson = string(tampered)
	_, err = rc.ReactivateGateway(ctx, bad)
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "platform:admin binding: %v", err)
	Expect(err.Error()).To(ContainSubstring("may restore only gateway:owner, gateway:admin, and gateway:viewer bindings"))
	original[0]["role_id"] = adminRoleID
	tampered, _ = json.Marshal(original)
	bad = reactivateRequest(f, restore.ID)
	bad.RoleBindingsJson = string(tampered)
	_, err = rc.ReactivateGateway(ctx, bad)
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "owner binding turned platform:admin: %v", err)
	Expect(err.Error()).To(ContainSubstring("may restore only gateway:owner, gateway:admin, and gateway:viewer bindings"))
	var injected, liveAdmin int64
	Expect(session().Raw(`SELECT count(*) FROM role_bindings WHERE id = ?`, injectedID).Scan(&injected).Error).NotTo(HaveOccurred())
	Expect(injected).To(BeZero(), "the refused binding was written")
	Expect(session().Raw(`SELECT count(*) FROM role_bindings WHERE role_id = ? AND user_id = ? AND deleted_at IS NULL`,
		adminRoleID, f.ownerUserID).Scan(&liveAdmin).Error).NotTo(HaveOccurred())
	Expect(liveAdmin).To(BeZero(), "the owner holds platform:admin")
	var ownerDeleted bool
	Expect(session().Raw(`SELECT deleted_at IS NOT NULL FROM role_bindings WHERE id = ?`, f.bindingID).
		Scan(&ownerDeleted).Error).NotTo(HaveOccurred())
	Expect(ownerDeleted).To(BeTrue(), "the refused restore undeleted the owner binding")

	still, _ := gateways.Service(envServices()).GetUnscoped(ctx, f.gatewayID)
	Expect(still.DeletedAt.Valid).To(BeTrue())

	resp, err := rc.ReactivateGateway(ctx, reactivateRequest(f, restore.ID))
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.GetGatewayId()).To(Equal(f.gatewayID))

	live, svcErr := gateways.Service(envServices()).Get(ctx, f.gatewayID)
	Expect(svcErr).To(BeNil(), "the gateway is live again")
	Expect(live.ID).To(Equal(f.gatewayID))
	Expect(live.Namespace).To(Equal(f.namespace))
	Expect(live.ClusterId).To(Equal(f.b.id))
	Expect(live.Name).To(Equal(before.Name))
	Expect(live.DeletionFinalizedAt).To(BeNil())
	Expect(live.Generation).To(Equal(before.Generation + 1))
	Expect(live.ObservedGeneration).To(BeNumerically("<", live.Generation))
	Expect(*live.Phase).To(Equal("Pending"))
	Expect(live.Status).To(BeNil())
	Expect(live.Image).To(BeNil())
	Expect(*live.TargetBundle).To(Equal("bundle-1"))
	Expect(*live.WorkspaceMode).To(Equal("managed"))
	Expect(*live.Placement).To(MatchJSON(*before.Placement))
	Expect(*live.Oidc).To(MatchJSON(*before.Oidc))

	binding, svcErr := roleBindings.Service(envServices()).Get(ctx, f.bindingID)
	Expect(svcErr).To(BeNil(), "the owner binding is undeleted")
	Expect(*binding.UserID).To(Equal(f.ownerUserID))

	for _, id := range []string{f.accountID, f.expiredAccountID} {
		row := accountRow(f.gatewayID, id)
		Expect(row.Status).To(Equal(serviceAccounts.StatusRestoring))
		Expect(row.KeycloakClientUUID).To(BeEmpty())
		Expect(row.KeycloakClientID).To(Equal("hs-sa-" + f.gatewayID + "-" + id))
	}

	// The reactivation is a create event that supersedes the delete tombstone,
	// and a create convergence window is open.
	Expect(eventCount("Gateways", f.gatewayID, "Create")).To(BeNumerically(">=", 1))
	Expect(eventCount("RoleBindings", f.bindingID, "Create")).To(BeNumerically(">=", 1))
	var openChange string
	Expect(session().Raw(`SELECT COALESCE(open_change_type, '') FROM gateway_convergence WHERE gateway_id = ?`, f.gatewayID).
		Scan(&openChange).Error).NotTo(HaveOccurred())
	Expect(openChange).To(Equal("create"))

	// Idempotent for the same restore.
	_, err = rc.ReactivateGateway(ctx, reactivateRequest(f, restore.ID))
	Expect(err).NotTo(HaveOccurred())
	again, _ := gateways.Service(envServices()).Get(ctx, f.gatewayID)
	Expect(again.Generation).To(Equal(live.Generation))
}

// Verifies: GTW-BKP-12.01
func TestRestoreServiceAccountClientsAndCompletion(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	f := newRestoreFixture(t, true)
	restore := createRestore(f, f.a)
	rc := restoreClient(t, h)
	ctx := context.Background()
	setPhase(rc, restore.ID, gatewayRestores.PhaseRestoring)
	_, err := rc.ReactivateGateway(ctx, reactivateRequest(f, restore.ID))
	Expect(err).NotTo(HaveOccurred())

	items := []backupcontract.ServiceAccountItem{
		{ID: f.accountID, ClientID: "hs-sa-" + f.gatewayID + "-" + f.accountID, ClientSecret: "restored-secret-1", Subject: "old-subject-1"},
		{ID: f.expiredAccountID, ClientID: "hs-sa-" + f.gatewayID + "-" + f.expiredAccountID, ClientSecret: "restored-secret-2", Subject: "old-subject-2"},
	}
	itemsJSON, _ := json.Marshal(items)

	// The reactivation kept each backed-up subject server-side.
	Expect(accountRow(f.gatewayID, f.accountID).RestoreOldSubject).To(Equal("old-subject-1"))

	// A request that leaves out a restoring account is refused and creates
	// no client.
	partial, _ := json.Marshal(items[:1])
	_, err = rc.RestoreServiceAccountClients(ctx, &pb.RestoreServiceAccountClientsRequest{RestoreId: restore.ID, ServiceAccountsJson: string(partial)})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "partial request: %v", err)
	Expect(status.Convert(err).Message()).To(ContainSubstring(f.expiredAccountID))
	Expect(provisioner.callsFor(f.gatewayID)).To(BeEmpty())

	// A request that names another backed-up subject is refused.
	forged := append([]backupcontract.ServiceAccountItem(nil), items...)
	forged[0].Subject = "someone-else"
	forgedJSON, _ := json.Marshal(forged)
	_, err = rc.RestoreServiceAccountClients(ctx, &pb.RestoreServiceAccountClientsRequest{RestoreId: restore.ID, ServiceAccountsJson: string(forgedJSON)})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "forged backed-up subject: %v", err)

	// A provisioner failure is reported per account and leaves it restoring.
	provisioner.failFor(items[0].ClientID)
	first, err := rc.RestoreServiceAccountClients(ctx, &pb.RestoreServiceAccountClientsRequest{RestoreId: restore.ID, ServiceAccountsJson: string(itemsJSON)})
	Expect(err).NotTo(HaveOccurred())
	byID := map[string]*pb.RestoredServiceAccount{}
	for _, a := range first.GetServiceAccounts() {
		byID[a.GetId()] = a
	}
	Expect(byID[f.accountID].GetStatus()).To(Equal(serviceAccounts.StatusError))
	Expect(accountRow(f.gatewayID, f.accountID).Status).To(Equal(serviceAccounts.StatusRestoring))
	Expect(byID[f.expiredAccountID].GetStatus()).To(Equal(serviceAccounts.StatusExpired))

	second, err := rc.RestoreServiceAccountClients(ctx, &pb.RestoreServiceAccountClientsRequest{RestoreId: restore.ID, ServiceAccountsJson: string(itemsJSON)})
	Expect(err).NotTo(HaveOccurred())
	for _, a := range second.GetServiceAccounts() {
		byID[a.GetId()] = a
	}
	live := byID[f.accountID]
	Expect(live.GetStatus()).To(Equal(serviceAccounts.StatusRestoring))
	Expect(live.GetOldSubject()).To(Equal("old-subject-1"))
	Expect(live.GetNewSubject()).To(Equal("new-subject-" + f.accountID))
	row := accountRow(f.gatewayID, f.accountID)
	Expect(row.KeycloakClientUUID).To(Equal("uuid-" + f.accountID))
	Expect(row.Subject).To(Equal("new-subject-" + f.accountID))
	expired := accountRow(f.gatewayID, f.expiredAccountID)
	Expect(expired.Status).To(Equal(serviceAccounts.StatusExpired))

	// The provisioner got each backed-up client ID and secret once; the expired
	// account's client was created disabled.
	calls := provisioner.callsFor(f.gatewayID)
	Expect(calls).To(HaveLen(2))
	for _, c := range calls {
		switch c.ClientID {
		case items[0].ClientID:
			Expect(c.ClientSecret).To(Equal("restored-secret-1"))
			Expect(c.Disabled).To(BeFalse())
		case items[1].ClientID:
			Expect(c.ClientSecret).To(Equal("restored-secret-2"))
			Expect(c.Disabled).To(BeTrue())
		default:
			t.Fatalf("unexpected provision call %+v", c)
		}
	}
	// The secrets are not stored anywhere in the API database row.
	var raw string
	Expect(session().Raw(`SELECT row_to_json(a)::text FROM open_shell_gateway_service_accounts AS a WHERE id = ?`, f.accountID).
		Scan(&raw).Error).NotTo(HaveOccurred())
	Expect(raw).NotTo(ContainSubstring("restored-secret-1"))

	// A new subject other than the recreated client's is refused.
	_, err = rc.CompleteRestoredServiceAccounts(ctx, &pb.CompleteRestoredServiceAccountsRequest{RestoreId: restore.ID, ServiceAccounts: []*pb.RestoredServiceAccount{
		{Id: f.accountID, OldSubject: "old-subject-1", NewSubject: "someone-else", Status: serviceAccounts.StatusReady},
	}})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "forged subject: %v", err)
	// An old subject other than the backed-up one is refused, so the grant
	// move cannot be pointed at another subject's memberships.
	_, err = rc.CompleteRestoredServiceAccounts(ctx, &pb.CompleteRestoredServiceAccountsRequest{RestoreId: restore.ID, ServiceAccounts: []*pb.RestoredServiceAccount{
		{Id: f.accountID, OldSubject: "victim-subject", NewSubject: live.GetNewSubject(), Status: serviceAccounts.StatusReady},
	}})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "forged old subject: %v", err)

	_, err = rc.CompleteRestoredServiceAccounts(ctx, &pb.CompleteRestoredServiceAccountsRequest{RestoreId: restore.ID, ServiceAccounts: []*pb.RestoredServiceAccount{
		{Id: f.accountID, OldSubject: "old-subject-1", NewSubject: live.GetNewSubject(), Status: serviceAccounts.StatusReady},
		{Id: f.expiredAccountID, OldSubject: "old-subject-2", NewSubject: "new-subject-" + f.expiredAccountID, Status: serviceAccounts.StatusExpired},
	}})
	Expect(err).NotTo(HaveOccurred())
	Expect(accountRow(f.gatewayID, f.accountID).Status).To(Equal(serviceAccounts.StatusReady))
	Expect(accountRow(f.gatewayID, f.accountID).RestoreOldSubject).To(BeEmpty(), "cleared once the restore of the account is final")

	var membership workspaceMemberships.WorkspaceMembership
	Expect(session().Take(&membership, "id = ?", f.membershipID).Error).NotTo(HaveOccurred())
	Expect(membership.Subject).To(Equal(live.GetNewSubject()))
	Expect(membership.Name).To(Equal(workspaceMemberships.DeriveName(f.workspaceID, live.GetNewSubject())))
	Expect(eventCount("WorkspaceMemberships", f.membershipID, "Update")).To(BeNumerically(">=", 1))
	var other workspaceMemberships.WorkspaceMembership
	Expect(session().Take(&other, "id = ?", f.otherMembership).Error).NotTo(HaveOccurred())
	Expect(other.Subject).To(Equal("old-subject-1"), "another gateway's membership is untouched")

	// Completing again is a no-op.
	_, err = rc.CompleteRestoredServiceAccounts(ctx, &pb.CompleteRestoredServiceAccountsRequest{RestoreId: restore.ID, ServiceAccounts: []*pb.RestoredServiceAccount{
		{Id: f.accountID, OldSubject: "old-subject-1", NewSubject: live.GetNewSubject(), Status: serviceAccounts.StatusReady},
	}})
	Expect(err).NotTo(HaveOccurred())
}

func TestFailedRestoreMovesRestoringAccountsToError(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	f := newRestoreFixture(t, true)
	restore := createRestore(f, f.a)
	rc := restoreClient(t, h)
	ctx := context.Background()
	setPhase(rc, restore.ID, gatewayRestores.PhaseRestoring)
	_, err := rc.ReactivateGateway(ctx, reactivateRequest(f, restore.ID))
	Expect(err).NotTo(HaveOccurred())

	message := "restore step 3 (database) failed"
	_, err = rc.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: restore.ID, Phase: gatewayRestores.PhaseFailed, Message: message})
	Expect(err).NotTo(HaveOccurred())
	row := accountRow(f.gatewayID, f.accountID)
	Expect(row.Status).To(Equal(serviceAccounts.StatusError))
	Expect(*row.LastError).To(Equal("restore_failed"))

	got, err := rc.GetGatewayRestore(ctx, &pb.GetGatewayRestoreRequest{Id: restore.ID})
	Expect(err).NotTo(HaveOccurred())
	Expect(got.GetGatewayRestore().GetPhase()).To(Equal(gatewayRestores.PhaseFailed))
	Expect(got.GetGatewayRestore().GetMessage()).To(Equal(message))

	// Writes that need a Restoring restore are refused after it failed.
	_, err = rc.RestoreServiceAccountClients(ctx, &pb.RestoreServiceAccountClientsRequest{RestoreId: restore.ID})
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition))
}

// Verifies: GTW-BKP-03.02
func TestGRPCListAndWatchAreFilteredByCluster(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	h.StartControllersServer()
	fa := newRestoreFixture(t, true)
	fb := newRestoreFixture(t, true)
	onA := createRestore(fa, fa.a)
	onB := createRestore(fb, fb.b)
	rc := restoreClient(t, h)

	list, err := rc.ListGatewayRestores(context.Background(), &pb.ListGatewayRestoresRequest{ClusterId: &fa.a.id})
	Expect(err).NotTo(HaveOccurred())
	Expect(list.GetItems()).To(HaveLen(1))
	Expect(list.GetItems()[0].GetMetadata().GetId()).To(Equal(onA.ID))

	watchCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stream, err := rc.WatchGatewayRestores(watchCtx, &pb.WatchGatewayRestoresRequest{ClusterId: &fa.a.id})
	Expect(err).NotTo(HaveOccurred())
	_, err = stream.Header()
	Expect(err).NotTo(HaveOccurred())

	setPhase(rc, onB.ID, gatewayRestores.PhaseVerifying)
	setPhase(rc, onA.ID, gatewayRestores.PhaseVerifying)
	event, err := stream.Recv()
	Expect(err).NotTo(HaveOccurred())
	Expect(event.GetResourceId()).To(Equal(onA.ID), "the watch for cluster A skips cluster B's restore")
	Expect(event.GetGatewayRestore().GetPhase()).To(Equal(gatewayRestores.PhaseVerifying))
}

// A restore that failed after reactivation holds its live gateway's
// provisioning, and the hold is rebuilt from the restore records after a
// controller restart (GTW-BKP-11). The API server therefore refuses to delete
// it until the gateway is deleted.
func TestFailedRestoreHoldingALiveGatewayCannotBeDeleted(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newRestoreFixture(t, true)
	restore := createRestore(f, f.a)
	rc := restoreClient(t, h)
	ctx := context.Background()
	setPhase(rc, restore.ID, gatewayRestores.PhaseRestoring)
	_, err := rc.ReactivateGateway(ctx, reactivateRequest(f, restore.ID))
	Expect(err).NotTo(HaveOccurred())
	holds := true
	_, err = rc.UpdateGatewayRestoreStatus(ctx, &pb.UpdateGatewayRestoreStatusRequest{Id: restore.ID, Phase: gatewayRestores.PhaseFailed, HoldsGateway: &holds})
	Expect(err).NotTo(HaveOccurred())

	rest := h.NewAuthenticatedContext(h.NewRandAccount())
	resp, err := client.DefaultAPI.DeleteGatewayRestore(rest, restore.ID).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict), "delete a failed restore of a live gateway: %v", err)
	Expect(test.APIErrorReason(err)).To(ContainSubstring("delete the gateway first"))

	Expect(gateways.Service(envServices()).Delete(ctx, f.gatewayID)).To(BeNil())
	resp, err = client.DefaultAPI.DeleteGatewayRestore(rest, restore.ID).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(statusOf(resp)).To(Equal(http.StatusNoContent))
}
