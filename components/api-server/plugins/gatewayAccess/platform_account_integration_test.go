package gatewayAccess_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayAccess"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"gorm.io/gorm"
)

func session() *gorm.DB {
	return environments.Environment().Database.SessionFactory.New(context.Background())
}

// platformAccount stores a ready PlatformServiceAccount whose account user was
// created with the account's first name, the way the create flow does it. It
// returns the account.
func platformAccount(t *testing.T, name, creatorID, status string) *psa.PlatformServiceAccount {
	t.Helper()
	id := api.NewID()
	clientID := "hs-psa-" + id
	accountUserID, err := userService().UpsertByUsername(context.Background(), "service-account-"+clientID, nil, &name)
	Expect(err).NotTo(HaveOccurred())
	account := &psa.PlatformServiceAccount{
		Name: name, Status: status, UserID: &accountUserID, CreatedByUserID: &creatorID,
		KeycloakClientID: clientID, Subject: "subject-" + id,
	}
	account.ID = id
	Expect(session().Create(account).Error).NotTo(HaveOccurred())
	return account
}

func rename(account *psa.PlatformServiceAccount, name string) {
	Expect(session().Model(&psa.PlatformServiceAccount{}).Where("id = ?", account.ID).Update("name", name).Error).NotTo(HaveOccurred())
}

func names(items []gatewayAccess.GrantItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.Name == nil {
			out = append(out, "")
			continue
		}
		out = append(out, *item.Name)
	}
	return out
}

// Verifies: GTW-ACC-03.04, GTW-ACC-03.05, GTW-ACC-03.07
func TestAccessList_PlatformAccountShowsCurrentNameAndClientID(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-list-psa-name"
	owner := seed(t, gw, "psa-name-owner", roles.RoleGatewayOwner)
	nameOfPerson := "Carol Person"
	person, err := userService().UpsertByUsername(context.Background(), "psa-name-carol", nil, &nameOfPerson)
	Expect(err).NotTo(HaveOccurred())
	_, serr := rbService().SetGatewayRole(context.Background(), person, gw, roles.RoleGatewayAdmin)
	Expect(serr).To(BeNil())

	fleet := platformAccount(t, "fleet-bot", owner, psa.StatusReady)
	_, serr = rbService().SetGatewayRole(context.Background(), *fleet.UserID, gw, roles.RoleGatewayAdmin)
	Expect(serr).To(BeNil())
	rename(fleet, "deploy-bot")

	svc := accessSvc(realm())
	list := func(opts gatewayAccess.ListOptions) []gatewayAccess.GrantItem {
		opts.Page, opts.Size = 1, 50
		items, _, _, _, aerr := svc.List(context.Background(), gw, owner, opts)
		Expect(aerr).To(BeNil())
		return items
	}

	items := list(gatewayAccess.ListOptions{})
	var account, carol *gatewayAccess.GrantItem
	for index := range items {
		switch items[index].UserID {
		case *fleet.UserID:
			account = &items[index]
		case person:
			carol = &items[index]
		}
	}
	Expect(account).NotTo(BeNil())
	Expect(account.Name).To(HaveValue(Equal("deploy-bot")), "the row shows the current account name")
	Expect(account.ServiceAccountID).To(HaveValue(Equal(fleet.ID)))
	Expect(account.ClientID).To(HaveValue(Equal(fleet.KeycloakClientID)))
	Expect(account.Username).To(Equal("service-account-" + fleet.KeycloakClientID))
	Expect(carol).NotTo(BeNil())
	Expect(carol.ServiceAccountID).To(BeNil())
	Expect(carol.ClientID).To(BeNil())

	// Search matches the new name and the client ID, and not the old name.
	Expect(names(list(gatewayAccess.ListOptions{Search: "deploy"}))).To(Equal([]string{"deploy-bot"}))
	Expect(list(gatewayAccess.ListOptions{Search: "fleet"})).To(BeEmpty())
	Expect(names(list(gatewayAccess.ListOptions{Search: fleet.KeycloakClientID}))).To(Equal([]string{"deploy-bot"}))

	// The name sort places the account by its current name. The owner has no
	// display name, and PostgreSQL sorts a null last in ascending order.
	sorted := names(list(gatewayAccess.ListOptions{Sort: "name", Order: "asc"}))
	Expect(sorted).To(Equal([]string{"Carol Person", "deploy-bot", ""}))

	// The account user record keeps the name it was created with.
	accountUser, serr := userService().Get(context.Background(), *fleet.UserID)
	Expect(serr).To(BeNil())
	Expect(accountUser.Name).To(HaveValue(Equal("fleet-bot")))
}

// Verifies: GTW-ACC-03.06
func TestAccessList_TypeFilterAppliesBeforeTotalAndPaging(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-list-psa-type"
	owner := seed(t, gw, "psa-type-owner", roles.RoleGatewayOwner)
	seed(t, gw, "psa-type-admin", roles.RoleGatewayAdmin)
	seed(t, gw, "psa-type-admin-two", roles.RoleGatewayAdmin)
	for _, name := range []string{"type-bot-one", "type-bot-two"} {
		account := platformAccount(t, name, owner, psa.StatusReady)
		_, serr := rbService().SetGatewayRole(context.Background(), *account.UserID, gw, roles.RoleGatewayAdmin)
		Expect(serr).To(BeNil())
	}
	svc := accessSvc(realm())

	items, _, total, _, aerr := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 1, Type: gatewayAccess.TypeServiceAccount})
	Expect(aerr).To(BeNil())
	Expect(total).To(Equal(int64(2)))
	Expect(items).To(HaveLen(1))
	Expect(items[0].ServiceAccountID).NotTo(BeNil())
	second, _, _, _, aerr := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 2, Size: 1, Type: gatewayAccess.TypeServiceAccount})
	Expect(aerr).To(BeNil())
	Expect(second).To(HaveLen(1))
	Expect(second[0].UserID).NotTo(Equal(items[0].UserID))

	items, _, total, _, aerr = svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50, Type: gatewayAccess.TypeUser})
	Expect(aerr).To(BeNil())
	Expect(total).To(Equal(int64(3)))
	for _, item := range items {
		Expect(item.ServiceAccountID).To(BeNil())
	}

	_, _, total, _, aerr = svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	Expect(aerr).To(BeNil())
	Expect(total).To(Equal(int64(5)))
}

// Verifies: GTW-ACC-03.09
func TestAccessList_CanViewServiceAccount(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-list-psa-can-view"
	owner := seed(t, gw, "psa-view-owner", roles.RoleGatewayOwner)
	otherTeam := seed(t, "gw-list-psa-can-view-other", "psa-view-other-team", roles.RoleGatewayOwner)
	seed(t, gw, "psa-view-person", roles.RoleGatewayViewer)

	fleet := platformAccount(t, "view-fleet-bot", owner, psa.StatusReady)
	scanner := platformAccount(t, "view-security-scanner", otherTeam, psa.StatusReady)
	for account, accountOwner := range map[*psa.PlatformServiceAccount]string{fleet: owner, scanner: otherTeam} {
		Expect(session().Create(&psa.PlatformServiceAccountOwner{ServiceAccountID: account.ID, UserID: accountOwner, CreatedAt: time.Now()}).Error).NotTo(HaveOccurred())
	}
	_, serr := rbService().SetGatewayRole(context.Background(), *fleet.UserID, gw, roles.RoleGatewayAdmin)
	Expect(serr).To(BeNil())
	_, serr = rbService().SetGatewayRole(context.Background(), *scanner.UserID, gw, roles.RoleGatewayViewer)
	Expect(serr).To(BeNil())
	padmin := seedPlatformAdmin(t, "psa-view-padmin")
	svc := accessSvc(realm())

	canView := func(callerID string) map[string]*bool {
		items, _, _, _, aerr := svc.List(context.Background(), gw, callerID, gatewayAccess.ListOptions{Page: 1, Size: 50})
		Expect(aerr).To(BeNil())
		out := map[string]*bool{}
		for _, item := range items {
			out[item.UserID] = item.CanViewServiceAccount
		}
		return out
	}

	byOwner := canView(owner)
	Expect(byOwner).To(HaveLen(4))
	Expect(byOwner[*fleet.UserID]).To(HaveValue(BeTrue()))
	Expect(byOwner[*scanner.UserID]).To(HaveValue(BeFalse()))
	for userID, value := range byOwner {
		if userID != *fleet.UserID && userID != *scanner.UserID {
			Expect(value).To(BeNil(), "people rows carry no can_view_service_account")
		}
	}

	byAdmin := canView(padmin)
	Expect(byAdmin[*fleet.UserID]).To(HaveValue(BeTrue()))
	Expect(byAdmin[*scanner.UserID]).To(HaveValue(BeTrue()))

	// The account itself may read its own record (PLAT-PSA-06).
	byScanner := canView(*scanner.UserID)
	Expect(byScanner[*scanner.UserID]).To(HaveValue(BeTrue()))
	Expect(byScanner[*fleet.UserID]).To(HaveValue(BeFalse()))

	// The grant response is computed for the caller the same way.
	item, aerr := svc.ChangeRole(context.Background(), gw, owner, *scanner.UserID, gatewayAccess.ChangeRoleInput{Role: gatewayAccess.TierAdmin})
	Expect(aerr).To(BeNil())
	Expect(item.CanViewServiceAccount).To(HaveValue(BeFalse()))
}

// Verifies: GTW-ACC-16.01, GTW-ACC-16.02, GTW-ACC-16.03, GTW-ACC-16.04, GTW-ACC-16.05, GTW-ACC-16.06
func TestLookupServiceAccountByClientID(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-psa-lookup"
	ctx := context.Background()
	owner := seed(t, gw, "psa-lookup-owner", roles.RoleGatewayOwner)
	viewer := seed(t, gw, "psa-lookup-viewer", roles.RoleGatewayViewer)
	// Another team owns the accounts; user A owns only the gateway.
	otherTeam, err := userService().UpsertByUsername(ctx, "psa-lookup-other-team", nil, nil)
	Expect(err).NotTo(HaveOccurred())
	fleet := platformAccount(t, "lookup-fleet-bot", otherTeam, psa.StatusReady)
	member := platformAccount(t, "lookup-member-bot", otherTeam, psa.StatusReady)
	_, serr := rbService().SetGatewayRole(ctx, *member.UserID, gw, roles.RoleGatewayAdmin)
	Expect(serr).To(BeNil())
	disabled := platformAccount(t, "lookup-disabled-bot", otherTeam, psa.StatusDisabled)
	svc := accessSvc(realm())

	found, aerr := svc.LookupServiceAccount(ctx, gw, owner, fleet.KeycloakClientID)
	Expect(aerr).To(BeNil())
	Expect(found).To(Equal(gatewayAccess.ServiceAccountLookup{ID: fleet.ID, Name: "lookup-fleet-bot", Status: psa.StatusReady}))

	found, aerr = svc.LookupServiceAccount(ctx, gw, owner, member.KeycloakClientID)
	Expect(aerr).To(BeNil())
	Expect(found.HasAccess).To(BeTrue())
	Expect(found.Role).To(Equal(gatewayAccess.TierAdmin))

	found, aerr = svc.LookupServiceAccount(ctx, gw, owner, disabled.KeycloakClientID)
	Expect(aerr).To(BeNil())
	Expect(found.Status).To(Equal(psa.StatusDisabled))

	for _, clientID := range []string{"hs-psa-unknown", "lookup-fleet-bot", fleet.KeycloakClientID[:len(fleet.KeycloakClientID)-3]} {
		_, aerr = svc.LookupServiceAccount(ctx, gw, owner, clientID)
		Expect(aerr).NotTo(BeNil())
		Expect(aerr.Status).To(Equal(http.StatusNotFound), "client ID %q", clientID)
	}

	_, aerr = svc.LookupServiceAccount(ctx, gw, viewer, fleet.KeycloakClientID)
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))
}
