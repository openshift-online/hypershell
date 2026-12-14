package platformServiceAccounts_test

import (
	"context"
	"net/http"
	"sort"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
)

func gatewayIDs(items []psa.AccountGateway) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

// Verifies: PLAT-PSA-19.01, PLAT-PSA-19.02, PLAT-PSA-19.03, PLAT-PSA-19.04, PLAT-PSA-19.05, PLAT-PSA-19.06, PLAT-PSA-13.03, PLAT-PSA-13.04
func TestAccountGatewaysOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	dana := w.human("psa-gw-dana", true)
	lee := w.human("psa-gw-lee", true)
	root := w.human("psa-gw-root", false)
	Expect(w.bindings.SyncJWTRoles(ctx, root, []string{roles.RoleGatewayCreator, "platform:admin"})).To(Succeed())

	created, problem := w.service.Create(ctx, dana, psa.CreateInput{Name: "gw-fleet-bot"})
	Expect(problem).To(BeNil())
	account := created.Account
	accountUser := *account.UserID
	all := psa.GatewayListOptions{Page: 1, Size: 20}

	page, problem := w.service.Gateways(ctx, dana, account.ID, all)
	Expect(problem).To(BeNil())
	Expect(page.Items).To(BeEmpty())
	Expect(page.Total).To(BeZero())
	Expect(page.HiddenCount).To(BeZero())

	gwAuto := w.gateway("gw-auto")
	gwAlpha := w.gateway("gw-alpha")
	gwBeta := w.gateway("gw-beta")
	gwShared := w.gateway("gw-shared")
	gwCI := w.gateway("gw-ci")
	gwGone := w.gateway("gw-gone")
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, accountUser, gwAuto)).To(Succeed())
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, accountUser, gwShared)).To(Succeed())
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, lee, gwShared)).To(Succeed())
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, accountUser, gwCI)).To(Succeed())
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, accountUser, gwGone)).To(Succeed())
	for _, gatewayID := range []string{gwAlpha, gwBeta} {
		_, svcErr := w.bindings.SetGatewayRole(ctx, accountUser, gatewayID, roles.RoleGatewayViewer)
		Expect(svcErr).To(BeNil())
	}
	// A soft-deleted gateway is neither listed nor counted.
	Expect(w.session().Delete(&gateways.Gateway{}, "id = ?", gwGone).Error).NotTo(HaveOccurred())

	// dana owns the account, administers gw-alpha, and views gw-auto.
	_, svcErr := w.bindings.SetGatewayRole(ctx, dana, gwAlpha, roles.RoleGatewayAdmin)
	Expect(svcErr).To(BeNil())
	_, svcErr = w.bindings.SetGatewayRole(ctx, dana, gwAuto, roles.RoleGatewayViewer)
	Expect(svcErr).To(BeNil())

	page, problem = w.service.Gateways(ctx, dana, account.ID, all)
	Expect(problem).To(BeNil())
	Expect(page.Items).To(Equal([]psa.AccountGateway{
		{ID: gwAlpha, Name: "gw-alpha", Role: "user", SoleOwner: false},
		{ID: gwAuto, Name: "gw-auto", Role: "owner", SoleOwner: true},
	}))
	Expect(page.Total).To(Equal(int64(2)))
	Expect(page.HiddenCount).To(Equal(int64(3)), "gw-beta, gw-ci, and gw-shared are only counted")

	page, problem = w.service.Gateways(ctx, dana, account.ID, psa.GatewayListOptions{Page: 1, Size: 20, SoleOwner: true})
	Expect(problem).To(BeNil())
	Expect(gatewayIDs(page.Items)).To(Equal([]string{gwAuto}))
	Expect(page.HiddenCount).To(Equal(int64(1)), "gw-ci is solely owned and hidden; gw-shared is not solely owned")

	// A platform admin sees every gateway, ordered by name.
	page, problem = w.service.Gateways(ctx, root, account.ID, all)
	Expect(problem).To(BeNil())
	Expect(gatewayIDs(page.Items)).To(Equal([]string{gwAlpha, gwAuto, gwBeta, gwCI, gwShared}))
	Expect(page.Items[4].Role).To(Equal("owner"))
	Expect(page.Items[4].SoleOwner).To(BeFalse())
	Expect(page.HiddenCount).To(BeZero())

	page, problem = w.service.Gateways(ctx, root, account.ID, psa.GatewayListOptions{Page: 2, Size: 2})
	Expect(problem).To(BeNil())
	Expect(gatewayIDs(page.Items)).To(Equal([]string{gwBeta, gwCI}))
	Expect(page.Total).To(Equal(int64(5)))

	// The account itself holds a role on each gateway, so it sees them all.
	page, problem = w.service.Gateways(ctx, accountUser, account.ID, all)
	Expect(problem).To(BeNil())
	Expect(page.Total).To(Equal(int64(5)))
	Expect(page.HiddenCount).To(BeZero())

	// lee co-owns gw-shared but cannot read the account.
	_, problem = w.service.Gateways(ctx, lee, account.ID, all)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusNotFound))

	// The deletion refusal uses the same split as the list with sole_owner.
	_, _, problem = w.service.Delete(ctx, dana, account.ID)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Code).To(Equal("service_account_sole_gateway_owner"))
	Expect(problem.Fields).To(HaveKeyWithValue("gateway_ids", []string{gwAuto}))
	Expect(problem.Fields).To(HaveKeyWithValue("hidden_count", int64(1)))
	Expect(problem.Message).To(ContainSubstring(gwAuto))
	Expect(problem.Message).NotTo(ContainSubstring(gwCI))
	Expect(problem.Message).NotTo(ContainSubstring("gw-ci"))

	_, _, problem = w.service.Delete(ctx, root, account.ID)
	Expect(problem).NotTo(BeNil())
	both := []string{gwAuto, gwCI}
	sort.Strings(both)
	Expect(problem.Fields).To(HaveKeyWithValue("gateway_ids", both))
	Expect(problem.Fields).To(HaveKeyWithValue("hidden_count", int64(0)))
}
