package authz_test

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"

	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// revocationFixture creates a CIProvider with a realized IdP alias and a
// Gateway on clusterID ("" for an unassigned gateway), and returns their ids.
func revocationFixture(t *testing.T, session *gorm.DB, clusterID string) (providerID, gatewayID string) {
	t.Helper()
	alias := "github-actions-" + short()
	provider := &ciProviders.CIProvider{
		Name: "cip-rev-" + short(), Forge: "github", Issuer: "https://issuer.example/" + short(),
		JwksUrl: "https://example.test/jwks", Audience: "hypershell", StatusIdpAlias: &alias,
	}
	provider.ID = api.NewID()
	Expect(session.Create(provider).Error).NotTo(HaveOccurred())
	mode := "managed"
	gw := &gateways.Gateway{Name: "gw-rev-" + short(), ClusterId: clusterID, WorkspaceMode: &mode}
	gw.ID = api.NewID()
	Expect(session.Create(gw).Error).NotTo(HaveOccurred())
	return provider.ID, gw.ID
}

func revocationTrust(t *testing.T, session *gorm.DB, providerID, gatewayID string) string {
	t.Helper()
	repo := "acme-" + short() + "/app"
	trust := &ciTrusts.CITrust{
		Name: "ct-rev-" + short(), CIProviderID: providerID, GatewayID: gatewayID,
		SubjectRepository: &repo, Role: "openshell-user",
	}
	trust.ID = api.NewID()
	Expect(session.Create(trust).Error).NotTo(HaveOccurred())
	return trust.ID
}

func pendingIDs(t *testing.T, svc ciTrusts.CITrustService, clusterID string) []string {
	t.Helper()
	items, _, svcErr := svc.ListPendingRevocations(context.Background(), clusterID, 0, 500)
	Expect(svcErr).To(BeNil())
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

// A delete records a revocation-pending tombstone with the revocation context;
// the tombstone is hidden from normal reads, listed as pending for its own
// cluster only, and finalized once.
// Verifies: PLAT-CITR-29.01, PLAT-CITR-29.06
func TestCITrustDeleteRecordsPendingTombstoneAndFinalizes(t *testing.T) {
	RegisterTestingT(t)
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	svc := ciTrusts.Service(&environments.Environment().Services)
	cluster := "cluster-rev-" + short()
	providerID, gatewayID := revocationFixture(t, session, cluster)
	id := revocationTrust(t, session, providerID, gatewayID)
	liveID := revocationTrust(t, session, providerID, gatewayID)

	Expect(svc.Delete(ctx, id)).To(BeNil())

	_, svcErr := svc.Get(ctx, id)
	Expect(svcErr).NotTo(BeNil())
	Expect(svcErr.Is404()).To(BeTrue(), "a tombstone must not appear in a normal read")

	tomb, svcErr := svc.GetIncludingDeleted(ctx, id)
	Expect(svcErr).To(BeNil())
	Expect(tomb.IsTombstone()).To(BeTrue())
	Expect(tomb.RevocationState).To(HaveValue(Equal(ciTrusts.RevocationStatePending)))
	Expect(tomb.RevocationClusterID).To(HaveValue(Equal(cluster)))
	Expect(tomb.RevocationGatewayClientID).To(HaveValue(Equal(gatewayID)))
	Expect(tomb.RevocationForge).To(HaveValue(Equal("github")))
	Expect(tomb.RevocationIdpAlias).NotTo(BeNil())

	Expect(pendingIDs(t, svc, cluster)).To(ConsistOf(id))
	Expect(pendingIDs(t, svc, "cluster-other-"+short())).To(BeEmpty())

	// Finalizing a live trust is refused and leaves it live (PLAT-CITR-29.06).
	svcErr = svc.FinalizeDeletion(ctx, liveID)
	Expect(svcErr).NotTo(BeNil())
	Expect(svcErr.Code).To(Equal(errors.ErrorConflict))
	live, svcErr := svc.Get(ctx, liveID)
	Expect(svcErr).To(BeNil())
	Expect(live.RevocationState).To(BeNil())

	Expect(svc.FinalizeDeletion(ctx, id)).To(BeNil())
	Expect(pendingIDs(t, svc, cluster)).To(BeEmpty())
	tomb, svcErr = svc.GetIncludingDeleted(ctx, id)
	Expect(svcErr).To(BeNil())
	Expect(tomb.RevocationState).To(HaveValue(Equal(ciTrusts.RevocationStateFinalized)))
	// A second finalize succeeds and changes nothing; an unknown id is NOT_FOUND.
	Expect(svc.FinalizeDeletion(ctx, id)).To(BeNil())
	svcErr = svc.FinalizeDeletion(ctx, api.NewID())
	Expect(svcErr).NotTo(BeNil())
	Expect(svcErr.Is404()).To(BeTrue())
}

// A trust on a gateway without an assigned cluster was never realized, so its
// tombstone is finalized at delete. A delete whose revocation context cannot
// be read fails and leaves the trust live.
// Verifies: PLAT-CITR-29
func TestCITrustDeleteUnassignedGatewayAndUnreadableContext(t *testing.T) {
	RegisterTestingT(t)
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	svc := ciTrusts.Service(&environments.Environment().Services)

	providerID, gatewayID := revocationFixture(t, session, "")
	id := revocationTrust(t, session, providerID, gatewayID)
	Expect(svc.Delete(ctx, id)).To(BeNil())
	tomb, svcErr := svc.GetIncludingDeleted(ctx, id)
	Expect(svcErr).To(BeNil())
	Expect(tomb.RevocationState).To(HaveValue(Equal(ciTrusts.RevocationStateFinalized)))

	cluster := "cluster-rev-" + short()
	_, gatewayID = revocationFixture(t, session, cluster)
	orphan := revocationTrust(t, session, "cip-missing-"+short(), gatewayID)
	Expect(svc.Delete(ctx, orphan)).NotTo(BeNil(), "an unreadable revocation context must fail the delete")
	live, svcErr := svc.Get(ctx, orphan)
	Expect(svcErr).To(BeNil(), "the failed delete must change nothing")
	Expect(live.IsTombstone()).To(BeFalse())
	Expect(pendingIDs(t, svc, cluster)).To(BeEmpty())
}

// A row soft-deleted before durable deletion has no revocation context; the
// migration marks it finalized, so it is not pending.
// Verifies: PLAT-CITR-29.09
func TestCITrustLegacyTombstoneIsFinalized(t *testing.T) {
	RegisterTestingT(t)
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	svc := ciTrusts.Service(&environments.Environment().Services)
	cluster := "cluster-rev-" + short()
	providerID, gatewayID := revocationFixture(t, session, cluster)
	id := revocationTrust(t, session, providerID, gatewayID)
	// The pre-change delete path: a plain soft delete without a context.
	Expect(session.Delete(&ciTrusts.CITrust{Meta: api.Meta{ID: id}}).Error).NotTo(HaveOccurred())

	Expect(session.Exec(ciTrusts.FinalizeLegacyTombstonesSQL).Error).NotTo(HaveOccurred())

	tomb, svcErr := svc.GetIncludingDeleted(ctx, id)
	Expect(svcErr).To(BeNil())
	Expect(tomb.RevocationState).To(HaveValue(Equal(ciTrusts.RevocationStateFinalized)))
	Expect(pendingIDs(t, svc, cluster)).To(BeEmpty())
	Expect(svc.FinalizeDeletion(ctx, id)).To(BeNil())
}

// A Gateway delete cascades to its CITrusts as revocation-pending tombstones,
// and the pending tombstone blocks the delete of its CIProvider until the
// revocation is finalized.
// Verifies: PLAT-CITR-05.03, PLAT-CITR-29
func TestGatewayDeleteTombstonesItsCITrusts(t *testing.T) {
	RegisterTestingT(t)
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	env := environments.Environment()
	svc := ciTrusts.Service(&env.Services)
	cluster := "cluster-rev-" + short()
	providerID, gatewayID := revocationFixture(t, session, cluster)
	id := revocationTrust(t, session, providerID, gatewayID)

	Expect(gateways.Service(&env.Services).Delete(ctx, gatewayID)).To(BeNil())

	tomb, svcErr := svc.GetIncludingDeleted(ctx, id)
	Expect(svcErr).To(BeNil())
	Expect(tomb.IsTombstone()).To(BeTrue(), "the Gateway delete must cascade to its CITrusts")
	Expect(tomb.RevocationState).To(HaveValue(Equal(ciTrusts.RevocationStatePending)))
	Expect(tomb.RevocationClusterID).To(HaveValue(Equal(cluster)))
	Expect(pendingIDs(t, svc, cluster)).To(ConsistOf(id))

	providers := ciProviders.Service(&env.Services)
	svcErr = providers.Delete(ctx, providerID)
	Expect(svcErr).NotTo(BeNil())
	Expect(svcErr.Code).To(Equal(errors.ErrorConflict), "a pending revocation must block the CIProvider delete")

	Expect(svc.FinalizeDeletion(ctx, id)).To(BeNil())
	Expect(providers.Delete(ctx, providerID)).To(BeNil())
}

// A live CITrust whose Gateway was deleted without the cascade (before it
// existed, or by an older API server during a rolling update) becomes a
// tombstone through the migration and the periodic sweep, with the context of
// the deleted Gateway as Delete records it.
// Verifies: PLAT-CITR-29
func TestCITrustOfPreviouslyDeletedGatewayIsTombstoned(t *testing.T) {
	RegisterTestingT(t)
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	env := environments.Environment()
	svc := ciTrusts.Service(&env.Services)
	dao := ciTrusts.NewCITrustDao(&env.Database.SessionFactory)
	cluster := "cluster-rev-" + short()

	providerID, plainGW := revocationFixture(t, session, cluster)
	plainID := revocationTrust(t, session, providerID, plainGW)
	_, oidcGW := revocationFixture(t, session, cluster)
	oidc := `{"client_id":"kc-custom-` + short() + `"}`
	Expect(session.Model(&gateways.Gateway{}).Where("id = ?", oidcGW).Update("oidc", oidc).Error).NotTo(HaveOccurred())
	oidcID := revocationTrust(t, session, providerID, oidcGW)
	_, unassignedGW := revocationFixture(t, session, "")
	unassignedID := revocationTrust(t, session, providerID, unassignedGW)
	_, liveGW := revocationFixture(t, session, cluster)
	liveID := revocationTrust(t, session, providerID, liveGW)
	// The Gateway delete without the cascade: the row only.
	for _, gw := range []string{plainGW, oidcGW, unassignedGW} {
		Expect(session.Delete(&gateways.Gateway{Meta: api.Meta{ID: gw}}).Error).NotTo(HaveOccurred())
	}

	n, err := dao.TombstoneTrustsOfDeletedGateways(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(n).To(BeNumerically(">=", 3))

	cases := []struct {
		id, gatewayID, state string
		oidc                 *string
	}{
		{plainID, plainGW, ciTrusts.RevocationStatePending, nil},
		{oidcID, oidcGW, ciTrusts.RevocationStatePending, &oidc},
		{unassignedID, unassignedGW, ciTrusts.RevocationStateFinalized, nil},
	}
	for _, tc := range cases {
		tomb, svcErr := svc.GetIncludingDeleted(ctx, tc.id)
		Expect(svcErr).To(BeNil())
		Expect(tomb.IsTombstone()).To(BeTrue())
		Expect(tomb.RevocationState).To(HaveValue(Equal(tc.state)), "trust on %s", tc.gatewayID)
		// The same client id Delete records (PLAT-CITR-13).
		wantClient, err := ciTrusts.GatewayKeycloakClientID(tc.gatewayID, tc.oidc)
		Expect(err).NotTo(HaveOccurred())
		Expect(tomb.RevocationGatewayClientID).To(HaveValue(Equal(wantClient)))
		Expect(tomb.RevocationForge).To(HaveValue(Equal("github")))
	}
	Expect(pendingIDs(t, svc, cluster)).To(ConsistOf(plainID, oidcID))
	live, svcErr := svc.Get(ctx, liveID)
	Expect(svcErr).To(BeNil(), "a trust on a live gateway stays live")
	Expect(live.IsTombstone()).To(BeFalse())

	// Idempotent.
	_, err = dao.TombstoneTrustsOfDeletedGateways(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(pendingIDs(t, svc, cluster)).To(ConsistOf(plainID, oidcID))
}

// The control-plane gRPC path of the durable deletion, on the real server with
// RBAC enforced: the owner cluster lists and finalizes its tombstone; another
// cluster cannot; a user caller, a platform:admin included, cannot use the
// deletion calls.
// Verifies: SEC-RBAC-27.06, SEC-RBAC-27.07, SEC-RBAC-27.08, PLAT-CITR-29.02
func TestCITrustDeletionCallsOverGRPC(t *testing.T) {
	RegisterTestingT(t)
	h, client := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	svc := ciTrusts.Service(&environments.Environment().Services)
	owner := registerSpoke(t, h, client)
	other := registerSpoke(t, h, client)
	admin := newPrincipal(t, h, "citrust-rev-admin-"+short(), realmRoles("platform:admin"))

	providerID, gatewayID := revocationFixture(t, session, owner.clusterID)
	id := revocationTrust(t, session, providerID, gatewayID)
	liveID := revocationTrust(t, session, providerID, gatewayID)
	Expect(svc.Delete(ctx, id)).To(BeNil())

	ownerTrusts := pb.NewCITrustServiceClient(owner.conn)
	otherTrusts := pb.NewCITrustServiceClient(other.conn)
	adminTrusts := pb.NewCITrustServiceClient(admin.conn)

	// The live list (ordered by id) has the live trust and not the tombstone.
	list, err := ownerTrusts.ListCITrusts(ctx, &pb.ListCITrustsRequest{Page: 1, Size: 500})
	Expect(err).NotTo(HaveOccurred())
	var listed []string
	for _, item := range list.GetItems() {
		listed = append(listed, item.GetMetadata().GetId())
	}
	Expect(listed).To(ContainElement(liveID))
	Expect(listed).NotTo(ContainElement(id))

	// The re-read of a delete event without a payload (PLAT-CITR-29.02).
	got, err := otherTrusts.GetCITrust(ctx, &pb.GetCITrustRequest{Id: id, IncludeDeleted: true})
	Expect(err).NotTo(HaveOccurred(), "include_deleted is a fleet-wide control-plane read")
	Expect(got.GetCiTrust().GetDeleted()).To(BeTrue())
	Expect(got.GetCiTrust().GetRevocationState()).To(Equal(ciTrusts.RevocationStatePending))
	Expect(got.GetCiTrust().GetRevocationClusterId()).To(Equal(owner.clusterID))
	_, err = ownerTrusts.GetCITrust(ctx, &pb.GetCITrustRequest{Id: id})
	Expect(status.Code(err)).To(Equal(codes.NotFound), "a tombstone is hidden without include_deleted")

	pending, err := ownerTrusts.ListPendingCITrustRevocations(ctx, &pb.ListPendingCITrustRevocationsRequest{ClusterId: owner.clusterID})
	Expect(err).NotTo(HaveOccurred())
	Expect(pending.GetItems()).To(HaveLen(1))
	Expect(pending.GetItems()[0].GetMetadata().GetId()).To(Equal(id))
	_, err = otherTrusts.ListPendingCITrustRevocations(ctx, &pb.ListPendingCITrustRevocationsRequest{ClusterId: owner.clusterID})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied), "another cluster cannot list the owner's tombstones")

	// SEC-RBAC-27.08: a platform:admin user cannot use the deletion calls.
	_, err = adminTrusts.GetCITrust(ctx, &pb.GetCITrustRequest{Id: id, IncludeDeleted: true})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied))
	_, err = adminTrusts.ListPendingCITrustRevocations(ctx, &pb.ListPendingCITrustRevocationsRequest{ClusterId: owner.clusterID})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied))
	_, err = adminTrusts.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: id})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied))

	// SEC-RBAC-27.07: another cluster cannot finalize; the tombstone stays pending.
	_, err = otherTrusts.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: id})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied))
	Expect(pendingIDs(t, svc, owner.clusterID)).To(ConsistOf(id))

	// SEC-RBAC-27.06: the owner finalizes; again is a no-op; a live trust is refused.
	_, err = ownerTrusts.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: id})
	Expect(err).NotTo(HaveOccurred())
	Expect(pendingIDs(t, svc, owner.clusterID)).To(BeEmpty())
	_, err = ownerTrusts.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: id})
	Expect(err).NotTo(HaveOccurred())
	_, err = ownerTrusts.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: liveID})
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition))
	_, err = ownerTrusts.FinalizeCITrustDeletion(ctx, &pb.FinalizeCITrustDeletionRequest{Id: api.NewID()})
	Expect(status.Code(err)).To(Equal(codes.NotFound))
}
