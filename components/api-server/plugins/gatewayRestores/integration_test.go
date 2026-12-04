package gatewayRestores_test

import (
	"context"
	"net/http"
	"testing"

	. "github.com/onsi/gomega"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// Verifies: GTW-BKP-02.01
func TestGatewayRestoreCRUD(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)

	// The backup outlives its gateway.
	backup, resp, err := client.DefaultAPI.GetGatewayBackup(ctx, f.backupID).Execute()
	Expect(err).NotTo(HaveOccurred(), "HTTP %d", statusOf(resp))
	Expect(backup.GetPhase()).To(Equal("Succeeded"))

	created, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(f.b.name)}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(created.GetPhase()).To(Equal(gatewayRestores.PhasePending))
	Expect(created.GetClusterId()).To(Equal(f.b.id))
	Expect(created.GetGatewayId()).To(Equal(f.gatewayID))
	Expect(created.GetTargetCluster()).To(Equal(f.b.name))
	Expect(created.GetRebuildSandboxes()).To(Equal(gatewayRestores.RebuildNone))
	Expect(created.GetKind()).To(Equal("GatewayRestore"))
	Expect(created.GetHref()).To(Equal("/api/hypershell/v1/gateway_restores/" + created.GetId()))

	got, resp, err := client.DefaultAPI.GetGatewayRestore(ctx, created.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "get: HTTP %d", statusOf(resp))
	Expect(got.GetBackupId()).To(Equal(f.backupID))

	list, resp, err := client.DefaultAPI.ListGatewayRestores(ctx).Search("cluster_id = '" + f.b.id + "'").Execute()
	Expect(err).NotTo(HaveOccurred(), "list: HTTP %d", statusOf(resp))
	Expect(list.Items).To(HaveLen(1))
	Expect(list.Items[0].GetId()).To(Equal(created.GetId()))

	// A non-terminal restore cannot be deleted, and neither can its backup.
	resp, err = client.DefaultAPI.DeleteGatewayRestore(ctx, created.GetId()).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict), "delete pending restore: %v", err)
	resp, err = client.DefaultAPI.DeleteGatewayBackup(ctx, f.backupID).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict), "delete backup in use: %v", err)

	rc := restoreClient(t, h)
	setPhase(rc, created.GetId(), gatewayRestores.PhaseFailed)
	resp, err = client.DefaultAPI.DeleteGatewayRestore(ctx, created.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))
	_, resp, _ = client.DefaultAPI.GetGatewayRestore(ctx, created.GetId()).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusNotFound))
}

// Verifies: GTW-BKP-15.01
func TestGatewayBackupInUseByRestoringRestoreCannotBeDeleted(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)
	created, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(f.a.name)}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	setPhase(restoreClient(t, h), created.GetId(), gatewayRestores.PhaseRestoring)

	resp, err = client.DefaultAPI.DeleteGatewayBackup(ctx, f.backupID).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict), "delete backup in use: %v", err)
}

// Verifies: GTW-BKP-09.01
func TestGatewayRestoreOfLiveGatewayIsRejected(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, false)

	_, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict))
	Expect(test.APIErrorReason(err)).To(ContainSubstring("still exists"))

	// Deleted but not finalized is also a conflict.
	f.deleteGateway(false)
	_, resp, err = client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict))
	Expect(test.APIErrorReason(err)).To(ContainSubstring("not finalized"))

	list, _, err := client.DefaultAPI.ListGatewayRestores(ctx).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(BeEmpty())
}

func TestGatewayRestorePreconditions(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)
	create := func(body openapi.GatewayRestore) (*openapi.GatewayRestore, int, string) {
		created, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).GatewayRestore(body).Execute()
		return created, statusOf(resp), test.APIErrorReason(err)
	}

	_, code, reason := create(openapi.GatewayRestore{BackupId: "no-such-backup"})
	Expect(code).To(Equal(http.StatusConflict), reason)

	_, code, reason = create(openapi.GatewayRestore{BackupId: f.backupID, RebuildSandboxes: strPtr("some")})
	Expect(code).To(Equal(http.StatusBadRequest), reason)

	first, code, reason := create(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(f.a.name), RebuildSandboxes: strPtr("all")})
	Expect(code).To(Equal(http.StatusCreated), reason)
	Expect(first.GetRebuildSandboxes()).To(Equal(gatewayRestores.RebuildAll))

	// A second restore of the same gateway waits for the first to finish.
	_, code, reason = create(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(f.b.name)})
	Expect(code).To(Equal(http.StatusConflict), reason)
	Expect(reason).To(ContainSubstring("in progress"))

	setPhase(restoreClient(t, h), first.GetId(), gatewayRestores.PhaseFailed)
	_, code, reason = create(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(f.b.name)})
	Expect(code).To(Equal(http.StatusCreated), reason)
}

// Verifies: GTW-BKP-09.02
func TestGatewayRestoreResolvesTargetFromStoredPlacement(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)
	kata := registerCluster(append([]string{"runtime/kata"}, backupCapabilities...)...)
	// A matching cluster without a backup store is never eligible.
	noStore := registerCluster("network/public", "provider/ibm")

	seen := map[string]bool{}
	rc := restoreClient(t, h)
	for i := 0; i < 8; i++ {
		created, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).
			GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID}).Execute()
		Expect(err).NotTo(HaveOccurred(), "create: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
		Expect(created.GetClusterId()).To(BeElementOf(f.a.id, f.b.id))
		Expect(created.GetClusterId()).NotTo(Equal(kata.id))
		Expect(created.GetClusterId()).NotTo(Equal(noStore.id))
		seen[created.GetClusterId()] = true
		setPhase(rc, created.GetId(), gatewayRestores.PhaseFailed)
	}
	Expect(len(seen)).To(BeNumerically(">=", 1))
}

// A gateway pinned to its cluster (no stored selector) is restored onto that
// cluster only while its control plane is connected; otherwise the create is
// a validation error naming the cluster, never a late-bound restore.
func TestGatewayRestoreOfPinnedGatewayNeedsAConnectedSourceCluster(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)
	Expect(session().Exec(`UPDATE gateways SET placement = NULL WHERE id = ?`, f.gatewayID).Error).NotTo(HaveOccurred())
	Expect(session().Exec(`UPDATE managed_clusters SET last_seen_at = now() - interval '1 day' WHERE id = ?`, f.a.id).Error).NotTo(HaveOccurred())

	_, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest), test.APIErrorReason(err))
	Expect(test.APIErrorReason(err)).To(And(ContainSubstring(f.a.name), ContainSubstring("no connected control plane")))

	Expect(session().Exec(`UPDATE managed_clusters SET last_seen_at = now() WHERE id = ?`, f.a.id).Error).NotTo(HaveOccurred())
	created, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	Expect(created.GetClusterId()).To(Equal(f.a.id))
}

// Verifies: GTW-BKP-09.03
func TestGatewayRestoreOntoClusterWithoutBackupStoreIsRejected(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)
	spoke0 := registerCluster("network/public", "provider/ibm")

	_, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(spoke0.name)}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest))
	reason := test.APIErrorReason(err)
	Expect(reason).To(ContainSubstring("managed-cluster/" + spoke0.name))
	Expect(reason).To(ContainSubstring(backupcontract.CapabilityGatewayBackup))

	_, resp, _ = client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr("no-such-cluster")}).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest))

	list, _, err := client.DefaultAPI.ListGatewayRestores(ctx).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(BeEmpty())
}

// Verifies: GTW-BKP-13.02
func TestGatewayRestoreRebuildSandboxes(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	f := newRestoreFixture(t, true)
	created, resp, err := client.DefaultAPI.CreateGatewayRestore(ctx).
		GatewayRestore(openapi.GatewayRestore{BackupId: f.backupID, TargetCluster: strPtr(f.a.name)}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	id := created.GetId()
	rc := restoreClient(t, h)
	rebuild := func(req openapi.GatewayRebuildSandboxesRequest) (*openapi.GatewayRestore, int, string) {
		out, resp, err := client.DefaultAPI.RebuildGatewayRestoreSandboxes(ctx, id).GatewayRebuildSandboxesRequest(req).Execute()
		return out, statusOf(resp), test.APIErrorReason(err)
	}

	// Not yet Succeeded: refused.
	_, code, reason := rebuild(openapi.GatewayRebuildSandboxesRequest{Sandboxes: []string{"dev/agent-1"}})
	Expect(code).To(Equal(http.StatusConflict), reason)

	sandboxes := sandboxesJSON("dev/agent-1:pending", "dev/agent-2:pending", "ci/runner:rebuilt")
	setPhase(rc, id, gatewayRestores.PhaseChecking)
	_, err = rc.UpdateGatewayRestoreStatus(context.Background(), &pb.UpdateGatewayRestoreStatusRequest{
		Id: id, Phase: gatewayRestores.PhaseSucceeded, SandboxesJson: &sandboxes,
	})
	Expect(err).NotTo(HaveOccurred())
	listed, _, err := client.DefaultAPI.GetGatewayRestore(ctx, id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(listed.Sandboxes).To(HaveLen(3))
	Expect(listed.Sandboxes[0].GetRebuildState()).To(Equal(backupcontract.RebuildPending))

	// Malformed names are validation errors; unknown and non-selectable names
	// are conflicts naming them.
	_, code, _ = rebuild(openapi.GatewayRebuildSandboxesRequest{Sandboxes: []string{"agent-1"}})
	Expect(code).To(Equal(http.StatusBadRequest))
	_, code, reason = rebuild(openapi.GatewayRebuildSandboxesRequest{Sandboxes: []string{"dev/nope"}})
	Expect(code).To(Equal(http.StatusConflict))
	Expect(reason).To(ContainSubstring("dev/nope"))
	_, code, reason = rebuild(openapi.GatewayRebuildSandboxesRequest{Sandboxes: []string{"ci/runner"}})
	Expect(code).To(Equal(http.StatusConflict))
	Expect(reason).To(ContainSubstring("ci/runner"))
	_, code, _ = rebuild(openapi.GatewayRebuildSandboxesRequest{})
	Expect(code).To(Equal(http.StatusBadRequest))

	out, code, reason := rebuild(openapi.GatewayRebuildSandboxesRequest{Sandboxes: []string{"dev/agent-1"}})
	Expect(code).To(Equal(http.StatusAccepted), reason)
	states := map[string]string{}
	for _, s := range out.Sandboxes {
		states[s.GetWorkspace()+"/"+s.GetName()] = s.GetRebuildState()
	}
	Expect(states).To(Equal(map[string]string{
		"dev/agent-1": backupcontract.RebuildRequested, "dev/agent-2": backupcontract.RebuildPending, "ci/runner": backupcontract.RebuildRebuilt,
	}))

	// Requested again: conflict. A stale control-plane list keeps the request.
	_, code, _ = rebuild(openapi.GatewayRebuildSandboxesRequest{Sandboxes: []string{"dev/agent-1"}})
	Expect(code).To(Equal(http.StatusConflict))
	_, err = rc.UpdateGatewayRestoreStatus(context.Background(), &pb.UpdateGatewayRestoreStatusRequest{
		Id: id, Phase: gatewayRestores.PhaseSucceeded, SandboxesJson: &sandboxes,
	})
	Expect(err).NotTo(HaveOccurred())
	kept, _, err := client.DefaultAPI.GetGatewayRestore(ctx, id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(kept.Sandboxes[0].GetRebuildState()).To(Equal(backupcontract.RebuildRequested), "a stale list keeps the request")

	// A restore with an open rebuild cannot be deleted.
	resp, err = client.DefaultAPI.DeleteGatewayRestore(ctx, id).Execute()
	Expect(statusOf(resp)).To(Equal(http.StatusConflict), "delete with open rebuild: %v", err)

	// all selects the remaining pending entry; with none left it is a conflict.
	out, code, reason = rebuild(openapi.GatewayRebuildSandboxesRequest{All: openapi.PtrBool(true)})
	Expect(code).To(Equal(http.StatusAccepted), reason)
	for _, s := range out.Sandboxes {
		if s.GetWorkspace()+"/"+s.GetName() == "ci/runner" {
			Expect(s.GetRebuildState()).To(Equal(backupcontract.RebuildRebuilt))
		} else {
			Expect(s.GetRebuildState()).To(Equal(backupcontract.RebuildRequested))
		}
	}
	_, code, reason = rebuild(openapi.GatewayRebuildSandboxesRequest{All: openapi.PtrBool(true)})
	Expect(code).To(Equal(http.StatusConflict), reason)

	// The control plane moves requested entries to rebuilding and then to rebuilt
	// or failed; a failed rebuild is selectable again by all.
	for _, list := range []string{
		sandboxesJSON("dev/agent-1:rebuilding", "dev/agent-2:rebuilding", "ci/runner:rebuilt"),
		sandboxesJSON("dev/agent-1:failed", "dev/agent-2:rebuilt", "ci/runner:rebuilt"),
	} {
		_, err = rc.UpdateGatewayRestoreStatus(context.Background(), &pb.UpdateGatewayRestoreStatusRequest{
			Id: id, Phase: gatewayRestores.PhaseSucceeded, SandboxesJson: &list,
		})
		Expect(err).NotTo(HaveOccurred())
	}
	_, code, reason = rebuild(openapi.GatewayRebuildSandboxesRequest{All: openapi.PtrBool(true)})
	Expect(code).To(Equal(http.StatusAccepted), reason)
}
