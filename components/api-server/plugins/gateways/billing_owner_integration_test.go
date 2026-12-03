package gateways

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestBillingOwnersFollowOldestCurrentOwner checks the owner selection behind
// hypershell_gateway_billing_owner_info against a real database: the oldest
// current gateway:owner wins, ties go to the lowest RoleBinding ID, a revoked
// or demoted owner hands over to the next-oldest, and deleted gateways are
// left out.
//
// Verifies: API-OBS-12.02, API-OBS-12.03, API-OBS-13.02
func TestBillingOwnersFollowOldestCurrentOwner(t *testing.T) {
	test.RegisterIntegration(t)

	ctx := context.Background()
	env := environments.Environment()
	sessionFactory := &env.Database.SessionFactory
	gatewayService := Service(&env.Services)
	userService := users.Service(&env.Services)
	bindingService := roleBindings.Service(&env.Services)
	writeCtx := rbac.WithGatewayWriterKind(ctx, rbac.GatewayWriterControlPlane)

	newGateway := func(name string) *Gateway {
		gw, err := gatewayService.Create(writeCtx, &Gateway{
			Name:           name,
			ClusterId:      "test-cluster",
			GatewayVersion: strPtr("0.0.109"),
		})
		Expect(err).To(BeNil())
		return gw
	}
	newUser := func(username string) string {
		id, err := userService.UpsertByUsername(ctx, username, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		return id
	}
	// grant gives the user a gateway role and pins the binding's created_at, so
	// the order does not depend on how fast the test runs.
	grant := func(userID, gatewayID, role, createdAt string) {
		_, serr := bindingService.SetGatewayRole(ctx, userID, gatewayID, role)
		Expect(serr).To(BeNil())
		g := (*sessionFactory).New(ctx)
		Expect(g.Exec(
			`UPDATE role_bindings SET created_at = ? WHERE user_id = ? AND gateway_id = ? AND deleted_at IS NULL`,
			createdAt, userID, gatewayID,
		).Error).To(Succeed())
	}
	ownerOf := func(gatewayID string) (GatewayBillingOwner, bool) {
		owners, err := newGatewayOwnershipDao(sessionFactory).BillingOwners(ctx)
		Expect(err).NotTo(HaveOccurred())
		for _, o := range owners {
			if o.GatewayID == gatewayID {
				return o, true
			}
		}
		return GatewayBillingOwner{}, false
	}

	gw := newGateway("billing-owner-main")
	creator := newUser("billing-owner-creator")
	second := newUser("billing-owner-second")
	viewer := newUser("billing-owner-viewer")
	grant(viewer, gw.ID, roles.RoleGatewayViewer, "2026-01-01T00:00:00Z")
	grant(creator, gw.ID, roles.RoleGatewayOwner, "2026-02-01T00:00:00Z")
	grant(second, gw.ID, roles.RoleGatewayOwner, "2026-03-01T00:00:00Z")

	// The oldest owner pays; an older viewer does not count. The owner's
	// display name and username come along for the name metric (API-OBS-13).
	owner, ok := ownerOf(gw.ID)
	Expect(ok).To(BeTrue())
	Expect(owner.GatewayID).To(Equal(gw.ID))
	Expect(owner.Namespace).To(Equal(gw.Namespace))
	Expect(owner.OwnerID).To(Equal(creator))
	Expect(owner.OwnerUsername).To(Equal("billing-owner-creator"))
	Expect(owner.OwnerDisplayName).To(BeNil())
	Expect(billingOwnerName(owner.OwnerDisplayName, owner.OwnerUsername)).To(Equal("billing-owner-creator"))

	// Demoting the billing owner hands the gateway to the next-oldest owner.
	_, serr := bindingService.SetGatewayRole(ctx, creator, gw.ID, roles.RoleGatewayViewer)
	Expect(serr).To(BeNil())
	owner, _ = ownerOf(gw.ID)
	Expect(owner.OwnerID).To(Equal(second))

	// A viewer promoted to owner keeps the created_at of the first grant, so
	// they now count from 2026-01-01 and become the billing owner.
	_, serr = bindingService.SetGatewayRole(ctx, viewer, gw.ID, roles.RoleGatewayOwner)
	Expect(serr).To(BeNil())
	owner, _ = ownerOf(gw.ID)
	Expect(owner.OwnerID).To(Equal(viewer))

	// Revoking the billing owner hands the gateway back to the next-oldest.
	_, serr = bindingService.RevokeGatewayAccess(ctx, viewer, gw.ID)
	Expect(serr).To(BeNil())
	owner, _ = ownerOf(gw.ID)
	Expect(owner.OwnerID).To(Equal(second))

	// Same grant time: the lowest RoleBinding ID wins.
	tie := newGateway("billing-owner-tie")
	tieA := newUser("billing-owner-tie-a")
	tieB := newUser("billing-owner-tie-b")
	grant(tieA, tie.ID, roles.RoleGatewayOwner, "2026-04-01T00:00:00Z")
	grant(tieB, tie.ID, roles.RoleGatewayOwner, "2026-04-01T00:00:00Z")
	var lowest string
	Expect((*sessionFactory).New(ctx).Raw(
		`SELECT user_id FROM role_bindings WHERE gateway_id = ? AND deleted_at IS NULL ORDER BY id ASC LIMIT 1`,
		tie.ID,
	).Scan(&lowest).Error).To(Succeed())
	owner, _ = ownerOf(tie.ID)
	Expect(owner.OwnerID).To(Equal(lowest))

	// The display name is read when the user has one.
	Expect((*sessionFactory).New(ctx).Exec(`UPDATE users SET name = ? WHERE id = ?`, "Second Owner", second).Error).To(Succeed())
	owner, _ = ownerOf(gw.ID)
	Expect(owner.OwnerID).To(Equal(second))
	Expect(billingOwnerName(owner.OwnerDisplayName, owner.OwnerUsername)).To(Equal("Second Owner"))

	// A deleted gateway reports no owner, even with a live binding.
	Expect((*sessionFactory).New(ctx).Exec(`UPDATE gateways SET deleted_at = now() WHERE id = ?`, tie.ID).Error).To(Succeed())
	_, ok = ownerOf(tie.ID)
	Expect(ok).To(BeFalse())
}
