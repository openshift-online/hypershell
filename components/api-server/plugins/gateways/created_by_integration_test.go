package gateways_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// Verifies: PLAT-DATA-36.01, PLAT-DATA-36.02, PLAT-DATA-36.03, PLAT-DATA-36.04, PLAT-DATA-36.05, PLAT-PSA-08.02
func TestGatewayCreatedByResolvesPlatformServiceAccounts(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := context.Background()
	admin := h.NewRandAccount()
	adminCtx := context.WithValue(ctx, openapi.ContextAccessToken, h.CreateJWTStringWithClaims(admin, jwt.MapClaims{
		"realm_access": map[string]interface{}{"roles": []interface{}{"platform:admin"}},
	}))

	env := environments.Environment()
	userService := users.Service(&env.Services)
	bindingService := roleBindings.Service(&env.Services)
	accountDao := psa.NewDao(&env.Database.SessionFactory)

	gateways, err := newGatewayList("psa-created-by", 3)
	Expect(err).NotTo(HaveOccurred())
	alice, err := userService.UpsertByUsername(ctx, "cb-alice", nil, nil)
	Expect(err).NotTo(HaveOccurred())
	zoe, err := userService.UpsertByUsername(ctx, "cb-zoe", nil, nil)
	Expect(err).NotTo(HaveOccurred())

	// A platform service account and its account user, as a create leaves
	// them. The user's display name is the first account name; the
	// created_by value must not come from it.
	accountID := api.NewID()
	firstName := "cb-fleet-bot"
	accountUser, err := userService.UpsertByUsername(ctx, rbac.PlatformServiceAccountUsernamePrefix+accountID, nil, &firstName)
	Expect(err).NotTo(HaveOccurred())
	account := &psa.PlatformServiceAccount{
		Name: firstName, Status: psa.StatusReady, UserID: &accountUser, CreatedByUserID: &alice,
		KeycloakClientID: "hs-psa-" + accountID, Subject: "subject-" + accountID,
	}
	account.ID = accountID
	Expect(accountDao.Create(ctx, account)).To(Succeed())

	Expect(bindingService.CreateGatewayOwnerBinding(ctx, alice, gateways[0].ID)).To(Succeed())
	Expect(bindingService.CreateGatewayOwnerBinding(ctx, accountUser, gateways[1].ID)).To(Succeed())
	Expect(bindingService.CreateGatewayOwnerBinding(ctx, zoe, gateways[2].ID)).To(Succeed())

	read := func(gatewayID string) openapi.Gateway {
		gateway, _, err := client.DefaultAPI.GetGateway(adminCtx, gatewayID).Execute()
		Expect(err).NotTo(HaveOccurred())
		return *gateway
	}
	sortedByCreator := func() []string {
		search := fmt.Sprintf("id in ('%s', '%s', '%s')", gateways[0].ID, gateways[1].ID, gateways[2].ID)
		list, _, err := client.DefaultAPI.ListGateways(adminCtx).Search(search).OrderBy("created_by asc").Execute()
		Expect(err).NotTo(HaveOccurred(), "Error sorting gateway list by creator: %v", err)
		names := make([]string, 0, len(list.Items))
		for _, item := range list.Items {
			names = append(names, item.GetCreatedBy())
		}
		return names
	}

	human := read(gateways[0].ID)
	Expect(human.GetCreatedBy()).To(Equal("cb-alice"))
	Expect(human.HasCreatedByServiceAccountId()).To(BeFalse())

	bot := read(gateways[1].ID)
	Expect(bot.GetCreatedBy()).To(Equal("cb-fleet-bot"))
	Expect(bot.GetCreatedByServiceAccountId()).To(Equal(accountID))

	list, _, err := client.DefaultAPI.ListGateways(adminCtx).Search(fmt.Sprintf("id in ('%s')", gateways[1].ID)).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(1))
	Expect(list.Items[0].GetCreatedBy()).To(Equal("cb-fleet-bot"))
	Expect(list.Items[0].GetCreatedByServiceAccountId()).To(Equal(accountID))

	Expect(sortedByCreator()).To(Equal([]string{"cb-alice", "cb-fleet-bot", "cb-zoe"}))

	list, _, err = client.DefaultAPI.ListGateways(adminCtx).Search("gateway_creators.username ilike '%cb-fleet-bot%'").Execute()
	Expect(err).NotTo(HaveOccurred(), "Error searching gateway list by creator: %v", err)
	Expect(list.Items).To(HaveLen(1))
	Expect(list.Items[0].GetId()).To(Equal(gateways[1].ID))

	// A rename shows on the next read, in sort, and in search.
	account.Name = "cb-zeta-bot"
	Expect(accountDao.Update(ctx, account)).To(Succeed())
	bot = read(gateways[1].ID)
	Expect(bot.GetCreatedBy()).To(Equal("cb-zeta-bot"))
	Expect(bot.GetCreatedByServiceAccountId()).To(Equal(accountID))
	Expect(sortedByCreator()).To(Equal([]string{"cb-alice", "cb-zeta-bot", "cb-zoe"}))
	list, _, err = client.DefaultAPI.ListGateways(adminCtx).Search("gateway_creators.username ilike '%cb-zeta-bot%'").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(1))

	// A deleted account holds no live binding, so the next-oldest live owner
	// becomes the creator.
	Expect(bindingService.CreateGatewayOwnerBinding(ctx, alice, gateways[1].ID)).To(Succeed())
	_, svcErr := bindingService.RevokeGatewayAccess(ctx, accountUser, gateways[1].ID)
	Expect(svcErr).To(BeNil())
	Expect(accountDao.SoftDelete(ctx, account)).To(Succeed())
	bot = read(gateways[1].ID)
	Expect(bot.GetCreatedBy()).To(Equal("cb-alice"))
	Expect(bot.HasCreatedByServiceAccountId()).To(BeFalse())
}
