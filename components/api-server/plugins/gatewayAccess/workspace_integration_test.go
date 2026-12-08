package gatewayAccess_test

import (
	"context"
	"net/http"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayAccess"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

func workspaceCreatorPtr(value bool) *bool { return &value }

// grantWorkspaceCreator grants the account the user tier plus the workspace
// creator flag through the facade, as an owner would.
func grantWorkspaceCreator(t *testing.T, svc gatewayAccess.Service, gatewayID, ownerID, serviceAccountID string) gatewayAccess.GrantItem {
	t.Helper()
	item, problem := svc.Grant(context.Background(), gatewayID, ownerID, gatewayAccess.GrantInput{
		ServiceAccountID: serviceAccountID, Role: gatewayAccess.TierUser,
		WorkspaceCreator: workspaceCreatorPtr(true),
	})
	Expect(problem).To(BeNil())
	return item
}

// Verifies: GTW-ACC-17.01, GTW-ACC-17.04, GTW-ACC-17.05
func TestOwnedWorkspace_AccountCreatesAndOwnsItsWorkspace(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	recordedWorkspaceCreates.reset()
	gw := "gw-owned-workspace"
	owner := seed(t, gw, "owned-workspace-owner", roles.RoleGatewayOwner)
	account := platformAccount(t, "oce-bot", owner, psa.StatusReady)

	svc := accessSvc(realm())
	item := grantWorkspaceCreator(t, svc, gw, owner, account.ID)
	Expect(item.Role).To(Equal(gatewayAccess.TierUser))
	Expect(item.WorkspaceCreator).To(BeTrue())

	owned, created, problem := svc.CreateOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).To(BeNil())
	Expect(created).To(BeTrue())
	Expect(owned.Workspace).To(Equal("oce-team-a"))

	// The facade asked the control plane to create the workspace with the
	// gateway bootstrap admin on behalf of the account's subject, so the account
	// itself needs no gateway admin role.
	creates := recordedWorkspaceCreates.snapshot()
	Expect(creates).To(HaveLen(1))
	Expect(creates[0].GatewayID).To(Equal(gw))
	Expect(creates[0].Subject).To(Equal(account.Subject))
	Expect(creates[0].Workspace).To(Equal("oce-team-a"))

	// Re-sending the same name is idempotent and creates nothing new.
	_, created, problem = svc.CreateOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).To(BeNil())
	Expect(created).To(BeFalse())
	Expect(recordedWorkspaceCreates.snapshot()).To(HaveLen(1))

	list, problem := svc.ListOwnedWorkspaces(context.Background(), gw, *account.UserID)
	Expect(problem).To(BeNil())
	Expect(list).To(HaveLen(1))
	Expect(list[0].Workspace).To(Equal("oce-team-a"))

	fetched, problem := svc.GetOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).To(BeNil())
	Expect(fetched.Workspace).To(Equal("oce-team-a"))
}

// Verifies: GTW-ACC-17.07
func TestOwnedWorkspace_AnotherIdentityWorkspaceIsRefused(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	recordedWorkspaceCreates.reset()
	gw := "gw-owned-workspace-refusal"
	owner := seed(t, gw, "owned-refusal-owner", roles.RoleGatewayOwner)
	account := platformAccount(t, "oce-bot", owner, psa.StatusReady)
	other := platformAccount(t, "other-bot", owner, psa.StatusReady)

	svc := accessSvc(realm())
	grantWorkspaceCreator(t, svc, gw, owner, account.ID)
	grantWorkspaceCreator(t, svc, gw, owner, other.ID)

	_, created, problem := svc.CreateOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).To(BeNil())
	Expect(created).To(BeTrue())

	_, _, problem = svc.CreateOwnedWorkspace(context.Background(), gw, *other.UserID, "oce-team-a")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))

	_, problem = svc.GetOwnedWorkspace(context.Background(), gw, *other.UserID, "oce-team-a")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))

	list, problem := svc.ListOwnedWorkspaces(context.Background(), gw, *other.UserID)
	Expect(problem).To(BeNil())
	Expect(list).To(BeEmpty())
	Expect(recordedWorkspaceCreates.snapshot()).To(HaveLen(1))
}

// Verifies: GTW-ACC-17.06
func TestOwnedWorkspace_WithoutTheGrantIsRefused(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	recordedWorkspaceCreates.reset()
	gw := "gw-owned-workspace-no-grant"
	owner := seed(t, gw, "owned-no-grant-owner", roles.RoleGatewayOwner)
	account := platformAccount(t, "oce-bot", owner, psa.StatusReady)
	_, serr := rbService().SetGatewayRole(context.Background(), *account.UserID, gw, roles.RoleGatewayViewer)
	Expect(serr).To(BeNil())

	svc := accessSvc(realm())
	_, _, problem := svc.CreateOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))
	Expect(recordedWorkspaceCreates.snapshot()).To(BeEmpty())

	list, problem := svc.ListOwnedWorkspaces(context.Background(), gw, *account.UserID)
	Expect(problem).To(BeNil())
	Expect(list).To(BeEmpty())
}

// Verifies: GTW-ACC-17.08
func TestOwnedWorkspace_GrantAddsNoGatewayAdminRole(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-owned-workspace-no-admin"
	owner := seed(t, gw, "owned-no-admin-owner", roles.RoleGatewayOwner)
	account := platformAccount(t, "oce-bot", owner, psa.StatusReady)

	svc := accessSvc(realm())
	grantWorkspaceCreator(t, svc, gw, owner, account.ID)

	// The Role Bridge input is the account's bindings: a user-tier grant only.
	// The flag is a facade capability and adds no openshell-admin mapping.
	items, _, _, _, problem := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	Expect(problem).To(BeNil())
	var found bool
	for _, item := range items {
		if item.UserID != *account.UserID {
			continue
		}
		found = true
		Expect(item.Role).To(Equal(gatewayAccess.TierUser))
		Expect(item.WorkspaceCreator).To(BeTrue())
	}
	Expect(found).To(BeTrue())
}

// Verifies: GTW-ACC-17.09
func TestOwnedWorkspace_OwnershipSurvivesAServiceRestart(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	recordedWorkspaceCreates.reset()
	gw := "gw-owned-workspace-restart"
	owner := seed(t, gw, "owned-restart-owner", roles.RoleGatewayOwner)
	account := platformAccount(t, "oce-bot", owner, psa.StatusReady)
	other := platformAccount(t, "other-bot", owner, psa.StatusReady)

	svc := accessSvc(realm())
	grantWorkspaceCreator(t, svc, gw, owner, account.ID)
	grantWorkspaceCreator(t, svc, gw, owner, other.ID)
	_, created, problem := svc.CreateOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).To(BeNil())
	Expect(created).To(BeTrue())

	// A fresh service over the same database is what an API server restart
	// leaves behind: no in-memory state to fall back on.
	restarted := gatewayAccess.ServiceFrom(&environments.Environment().Services)
	Expect(restarted).NotTo(BeNil())

	list, problem := restarted.ListOwnedWorkspaces(context.Background(), gw, *account.UserID)
	Expect(problem).To(BeNil())
	Expect(list).To(HaveLen(1))
	Expect(list[0].Workspace).To(Equal("oce-team-a"))

	items, _, _, _, problem := restarted.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	Expect(problem).To(BeNil())
	for _, item := range items {
		if item.UserID == *account.UserID {
			Expect(item.WorkspaceCreator).To(BeTrue())
		}
	}

	_, problem = restarted.GetOwnedWorkspace(context.Background(), gw, *other.UserID, "oce-team-a")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))
}

// Verifies: GTW-ACC-17.10
func TestOwnedWorkspace_RevokeReleasesTheNamesButNotTheGateway(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	recordedWorkspaceCreates.reset()
	gw := "gw-owned-workspace-revoke"
	owner := seed(t, gw, "owned-revoke-owner", roles.RoleGatewayOwner)
	account := platformAccount(t, "oce-bot", owner, psa.StatusReady)
	other := platformAccount(t, "other-bot", owner, psa.StatusReady)

	svc := accessSvc(realm())
	grantWorkspaceCreator(t, svc, gw, owner, account.ID)
	grantWorkspaceCreator(t, svc, gw, owner, other.ID)
	_, _, problem := svc.CreateOwnedWorkspace(context.Background(), gw, *account.UserID, "oce-team-a")
	Expect(problem).To(BeNil())

	Expect(svc.Revoke(context.Background(), gw, owner, *account.UserID)).To(BeNil())

	list, problem := svc.ListOwnedWorkspaces(context.Background(), gw, *account.UserID)
	Expect(problem).To(BeNil())
	Expect(list).To(BeEmpty())

	// The workspace itself stays on the gateway, so a later attempt on the same
	// name fails closed: the control plane reports that it already exists and the
	// facade never adopts it (409).
	gatewayAccess.SetDefaultWorkspaceBootstrapForTest(fakeDefaultWorkspaceBootstrap{
		createProblem: &defaultWorkspaceBootstrap.APIError{
			Status: http.StatusConflict, Code: "workspace_already_exists",
			Message: "workspace already exists on the gateway and is not owned by this identity",
		},
	})
	svc = accessSvc(realm())
	_, _, problem = svc.CreateOwnedWorkspace(context.Background(), gw, *other.UserID, "oce-team-a")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusConflict))
	Expect(recordedWorkspaceCreates.snapshot()).To(HaveLen(2))
}

// Verifies: GTW-ACC-17.03
func TestOwnedWorkspace_PersonCannotHoldTheGrant(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-owned-workspace-person"
	owner := seed(t, gw, "owned-person-owner", roles.RoleGatewayOwner)
	person := seed(t, gw, "owned-person", roles.RoleGatewayViewer)

	svc := accessSvc(realm())
	_, problem := svc.Grant(context.Background(), gw, owner, gatewayAccess.GrantInput{
		Username: "owned-person", Role: gatewayAccess.TierUser, WorkspaceCreator: workspaceCreatorPtr(true),
	})
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusBadRequest))

	_, _, problem = svc.CreateOwnedWorkspace(context.Background(), gw, person, "oce-team-a")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))
}
