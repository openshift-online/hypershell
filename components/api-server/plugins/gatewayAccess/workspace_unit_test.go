package gatewayAccess

import (
	"context"
	"net/http"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

const workspaceTestGateway = "gateway-id"

// accountUserID is the account user of the PlatformServiceAccount in these
// tests; otherUserID is a second account, and personUserID is a human user.
const (
	accountUserID    = "account-user"
	otherUserID      = "other-account-user"
	personUserID     = "person-user"
	ownerUserID      = "owner-user"
	adminUserID      = "admin-user"
	viewerUserID     = "viewer-user"
	platformAdminUID = "platform-admin-user"
)

// perUserBindingService keeps one effective role per user on the test gateway,
// so a caller's and a target's tiers are independent.
type perUserBindingService struct {
	byUser map[string]string
	set    []string
	revoke []string
}

func newPerUserBindingService() *perUserBindingService {
	return &perUserBindingService{byUser: map[string]string{
		ownerUserID:      roles.RoleGatewayOwner,
		adminUserID:      roles.RoleGatewayAdmin,
		viewerUserID:     roles.RoleGatewayViewer,
		platformAdminUID: roles.RolePlatformAdmin,
		accountUserID:    roles.RoleGatewayViewer,
		otherUserID:      roles.RoleGatewayViewer,
		personUserID:     roles.RoleGatewayViewer,
	}}
}

func (f *perUserBindingService) FindBindingsByUserID(_ context.Context, userID string) ([]rbac.BindingSummary, error) {
	roleName, found := f.byUser[userID]
	if !found {
		return nil, nil
	}
	gatewayID := workspaceTestGateway
	return []rbac.BindingSummary{{
		RoleName: roleName, Scope: roleBindings.ScopeGateway, GatewayID: &gatewayID,
	}}, nil
}

func (f *perUserBindingService) SetGatewayRole(_ context.Context, userID, _ string, roleName string) (*roleBindings.RoleBinding, *trexerrors.ServiceError) {
	f.byUser[userID] = roleName
	f.set = append(f.set, userID+":"+roleName)
	return nil, nil
}

func (f *perUserBindingService) RevokeGatewayAccess(_ context.Context, userID, _ string) (int, *trexerrors.ServiceError) {
	delete(f.byUser, userID)
	f.revoke = append(f.revoke, userID)
	return 1, nil
}

// testUserDirectory names the account users with the PlatformServiceAccount
// prefix so the facade treats them as service accounts.
type testUserDirectory struct{}

func (testUserDirectory) Get(_ context.Context, userID string) (*users.User, *trexerrors.ServiceError) {
	username := "person"
	switch userID {
	case accountUserID, otherUserID:
		username = rbac.PlatformServiceAccountUsernamePrefix + userID
	}
	return &users.User{Meta: api.Meta{ID: userID}, Username: username}, nil
}

func (testUserDirectory) UpsertByUsername(_ context.Context, username string, _, _ *string) (string, error) {
	return username, nil
}

type fakePlatformAccountDirectory struct{}

func (fakePlatformAccountDirectory) ByAccountID(_ context.Context, accountID string) (rbac.PlatformAccountIdentity, bool, error) {
	switch accountID {
	case "account":
		return rbac.PlatformAccountIdentity{AccountID: accountID, UserID: accountUserID, Subject: "account-subject", Active: true}, true, nil
	case "other-account":
		return rbac.PlatformAccountIdentity{AccountID: accountID, UserID: otherUserID, Subject: "other-subject", Active: true}, true, nil
	default:
		return rbac.PlatformAccountIdentity{}, false, nil
	}
}

func (fakePlatformAccountDirectory) ByUserID(_ context.Context, userID string) (rbac.PlatformAccountIdentity, bool, error) {
	switch userID {
	case accountUserID:
		return rbac.PlatformAccountIdentity{AccountID: "account", UserID: userID, Subject: "account-subject", Active: true}, true, nil
	case otherUserID:
		return rbac.PlatformAccountIdentity{AccountID: "other-account", UserID: userID, Subject: "other-subject", Active: true}, true, nil
	default:
		return rbac.PlatformAccountIdentity{}, false, nil
	}
}

// withPlatformAccounts registers the fake account directory and restores the
// previous registry when the test returns.
func withPlatformAccounts(t *testing.T) {
	t.Helper()
	previous := rbac.PlatformAccounts()
	rbac.RegisterPlatformAccountDirectory(fakePlatformAccountDirectory{})
	t.Cleanup(func() { rbac.RegisterPlatformAccountDirectory(previous) })
}

type workspaceTestDeps struct {
	service   Service
	dao       *fakeAccessDao
	bindings  *perUserBindingService
	bootstrap *fakeBootstrapService
}

func newWorkspaceTestDeps(t *testing.T) *workspaceTestDeps {
	t.Helper()
	dao := &fakeAccessDao{}
	bindings := newPerUserBindingService()
	bootstrap := &fakeBootstrapService{}
	service := NewService(
		dao, bindings, testUserDirectory{}, fakeDirectoryResolver{},
		db.NewNoOpLockFactory(), fakeGatewayLookup{}, bootstrap,
	)
	return &workspaceTestDeps{service: service, dao: dao, bindings: bindings, bootstrap: bootstrap}
}

func boolPtr(value bool) *bool { return &value }

// Verifies: GTW-ACC-17.02
func TestWorkspaceCreatorWritePolicyCensus(t *testing.T) {
	cases := []struct {
		name   string
		caller string
		status int
	}{
		{name: "owner may grant", caller: ownerUserID, status: http.StatusCreated},
		{name: "admin may grant", caller: adminUserID, status: http.StatusCreated},
		{name: "platform admin may grant without a binding", caller: platformAdminUID, status: http.StatusCreated},
		{name: "viewer may not grant", caller: viewerUserID, status: http.StatusForbidden},
		{name: "the account may not grant itself the flag", caller: accountUserID, status: http.StatusForbidden},
		{name: "non-member is refused", caller: "stranger", status: http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withPlatformAccounts(t)
			deps := newWorkspaceTestDeps(t)
			_, problem := deps.service.Grant(context.Background(), workspaceTestGateway, tc.caller, GrantInput{
				ServiceAccountID: "account", Role: TierUser, WorkspaceCreator: boolPtr(true),
			})
			if tc.status == http.StatusCreated {
				if problem != nil {
					t.Fatalf("Grant() problem = %#v, want success", problem)
				}
				if !deps.dao.creators[accountUserID] {
					t.Fatal("the workspace creator grant was not stored")
				}
				return
			}
			if problem == nil || problem.Status != tc.status {
				t.Fatalf("Grant() problem = %#v, want status %d", problem, tc.status)
			}
			if deps.dao.creators[accountUserID] {
				t.Fatal("a refused grant stored the workspace creator flag")
			}
		})
	}
}

// Verifies: GTW-ACC-17.02
func TestTheAccountCannotSetItsOwnWorkspaceCreatorFlag(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.roleName = roles.RoleGatewayViewer

	_, problem := deps.service.ChangeRole(context.Background(), workspaceTestGateway, accountUserID, accountUserID, ChangeRoleInput{
		WorkspaceCreator: boolPtr(true),
	})
	if problem == nil || problem.Status != http.StatusForbidden {
		t.Fatalf("ChangeRole() problem = %#v, want 403", problem)
	}
	if deps.dao.creators[accountUserID] {
		t.Fatal("the account granted itself the workspace creator flag")
	}
}

// Verifies: GTW-ACC-17.03
func TestWorkspaceCreatorRequiresAUserTierServiceAccount(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)

	_, problem := deps.service.Grant(context.Background(), workspaceTestGateway, ownerUserID, GrantInput{
		Username: "person", Role: TierUser, WorkspaceCreator: boolPtr(true),
	})
	if problem == nil || problem.Status != http.StatusBadRequest {
		t.Fatalf("person grant problem = %#v, want 400", problem)
	}

	_, problem = deps.service.Grant(context.Background(), workspaceTestGateway, ownerUserID, GrantInput{
		ServiceAccountID: "account", Role: TierAdmin, WorkspaceCreator: boolPtr(true),
	})
	if problem == nil || problem.Status != http.StatusBadRequest {
		t.Fatalf("admin-tier grant problem = %#v, want 400", problem)
	}

	// An admin may not set the flag on the account either: the change to the
	// user tier is allowed, but a person target is not.
	_, problem = deps.service.ChangeRole(context.Background(), workspaceTestGateway, ownerUserID, personUserID, ChangeRoleInput{
		Role: TierUser, WorkspaceCreator: boolPtr(true),
	})
	if problem == nil || problem.Status != http.StatusBadRequest {
		t.Fatalf("person change problem = %#v, want 400", problem)
	}
	if deps.dao.creators[personUserID] {
		t.Fatal("a person was granted the workspace creator flag")
	}
}

// Verifies: GTW-ACC-17.01
func TestChangeRoleSetsAndClearsTheWorkspaceCreatorFlag(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.roleName = roles.RoleGatewayViewer

	item, problem := deps.service.ChangeRole(context.Background(), workspaceTestGateway, ownerUserID, accountUserID, ChangeRoleInput{
		WorkspaceCreator: boolPtr(true),
	})
	if problem != nil {
		t.Fatalf("ChangeRole() problem = %#v, want success", problem)
	}
	if !item.WorkspaceCreator {
		t.Fatal("the returned grant does not report the workspace creator flag")
	}
	if !deps.dao.creators[accountUserID] {
		t.Fatal("the workspace creator flag was not stored")
	}
	if got := deps.bindings.byUser[accountUserID]; got != roles.RoleGatewayViewer {
		t.Fatalf("tier = %q, want the user tier unchanged", got)
	}

	item, problem = deps.service.ChangeRole(context.Background(), workspaceTestGateway, ownerUserID, accountUserID, ChangeRoleInput{
		WorkspaceCreator: boolPtr(false),
	})
	if problem != nil {
		t.Fatalf("ChangeRole() problem = %#v, want success", problem)
	}
	if item.WorkspaceCreator {
		t.Fatal("the flag was not cleared")
	}
	if deps.dao.creators[accountUserID] {
		t.Fatal("the stored workspace creator flag was not cleared")
	}
}

// Verifies: GTW-ACC-17.04
func TestCreateOwnedWorkspaceCreatesAndRecordsOwnership(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.roleName = roles.RoleGatewayViewer
	if err := deps.dao.setWorkspaceCreator(context.Background(), workspaceTestGateway, accountUserID); err != nil {
		t.Fatalf("seed grant: %v", err)
	}

	item, created, problem := deps.service.CreateOwnedWorkspace(context.Background(), workspaceTestGateway, accountUserID, "oce-team-a")
	if problem != nil {
		t.Fatalf("CreateOwnedWorkspace() problem = %#v", problem)
	}
	if !created || item.Workspace != "oce-team-a" || item.UserID != accountUserID {
		t.Fatalf("created = %v, item = %#v", created, item)
	}
	if deps.bootstrap.createCalls != 1 || deps.bootstrap.createdWorkspace != "oce-team-a" {
		t.Fatalf("provisioner calls = %d, workspace = %q", deps.bootstrap.createCalls, deps.bootstrap.createdWorkspace)
	}
	if deps.bootstrap.input.Subject != "account-subject" ||
		deps.bootstrap.input.SubjectType != defaultWorkspaceBootstrap.SubjectTypeServiceAccount ||
		deps.bootstrap.input.GatewayID != workspaceTestGateway {
		t.Fatalf("provisioner input = %#v", deps.bootstrap.input)
	}
	if len(deps.dao.owned) != 1 || deps.dao.owned[0].UserID != accountUserID {
		t.Fatalf("ownership records = %#v", deps.dao.owned)
	}
}

// Verifies: GTW-ACC-17.05
func TestCreateOwnedWorkspaceIsIdempotentForItsOwner(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.creators = map[string]bool{accountUserID: true}
	deps.dao.owned = []OwnedWorkspace{{GatewayID: workspaceTestGateway, UserID: accountUserID, Workspace: "oce-team-a"}}

	_, created, problem := deps.service.CreateOwnedWorkspace(context.Background(), workspaceTestGateway, accountUserID, "oce-team-a")
	if problem != nil {
		t.Fatalf("CreateOwnedWorkspace() problem = %#v", problem)
	}
	if created {
		t.Fatal("re-creating an owned workspace reported a creation")
	}
	if deps.bootstrap.createCalls != 0 {
		t.Fatalf("provisioner calls = %d, want 0", deps.bootstrap.createCalls)
	}
}

// Verifies: GTW-ACC-17.06
func TestCreateOwnedWorkspaceWithoutTheGrantIsRefused(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)

	_, _, problem := deps.service.CreateOwnedWorkspace(context.Background(), workspaceTestGateway, accountUserID, "oce-team-a")
	if problem == nil || problem.Status != http.StatusForbidden {
		t.Fatalf("CreateOwnedWorkspace() problem = %#v, want 403", problem)
	}
	if deps.bootstrap.createCalls != 0 || len(deps.dao.owned) != 0 {
		t.Fatal("a refused request reached the gateway or recorded ownership")
	}
}

// Verifies: GTW-ACC-17.07
func TestAnotherIdentityWorkspaceIsRefused(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.creators = map[string]bool{accountUserID: true, otherUserID: true}
	deps.dao.owned = []OwnedWorkspace{{GatewayID: workspaceTestGateway, UserID: otherUserID, Workspace: "oce-team-a"}}

	_, _, problem := deps.service.CreateOwnedWorkspace(context.Background(), workspaceTestGateway, accountUserID, "oce-team-a")
	if problem == nil || problem.Status != http.StatusForbidden {
		t.Fatalf("CreateOwnedWorkspace() problem = %#v, want 403", problem)
	}

	_, problem = deps.service.GetOwnedWorkspace(context.Background(), workspaceTestGateway, accountUserID, "oce-team-a")
	if problem == nil || problem.Status != http.StatusForbidden {
		t.Fatalf("GetOwnedWorkspace() problem = %#v, want 403", problem)
	}

	items, problem := deps.service.ListOwnedWorkspaces(context.Background(), workspaceTestGateway, accountUserID)
	if problem != nil {
		t.Fatalf("ListOwnedWorkspaces() problem = %#v", problem)
	}
	if len(items) != 0 {
		t.Fatalf("listed workspaces = %#v, want none", items)
	}
}

func TestGetOwnedWorkspaceReportsAnUnknownNameAsNotFound(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	if _, problem := deps.service.GetOwnedWorkspace(context.Background(), workspaceTestGateway, accountUserID, "unknown"); problem == nil ||
		problem.Status != http.StatusNotFound {
		t.Fatalf("GetOwnedWorkspace() problem = %#v, want 404", problem)
	}
}

// Verifies: GTW-ACC-17.10
func TestRevokeReleasesTheGrantAndOwnership(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.creators = map[string]bool{accountUserID: true}
	deps.dao.owned = []OwnedWorkspace{{GatewayID: workspaceTestGateway, UserID: accountUserID, Workspace: "oce-team-a"}}

	if problem := deps.service.Revoke(context.Background(), workspaceTestGateway, ownerUserID, accountUserID); problem != nil {
		t.Fatalf("Revoke() problem = %#v", problem)
	}
	if deps.dao.creators[accountUserID] {
		t.Fatal("the workspace creator flag survived the revoke")
	}
	if len(deps.dao.owned) != 0 {
		t.Fatalf("ownership records = %#v, want none", deps.dao.owned)
	}
	if deps.bootstrap.createCalls != 0 {
		t.Fatal("the revoke touched the gateway")
	}
}

// Verifies: GTW-ACC-17.03
func TestDemotionClearsTheWorkspaceCreatorFlag(t *testing.T) {
	withPlatformAccounts(t)
	deps := newWorkspaceTestDeps(t)
	deps.dao.creators = map[string]bool{accountUserID: true}
	deps.dao.owned = []OwnedWorkspace{{GatewayID: workspaceTestGateway, UserID: accountUserID, Workspace: "oce-team-a"}}

	if _, problem := deps.service.ChangeRole(context.Background(), workspaceTestGateway, ownerUserID, accountUserID, ChangeRoleInput{
		Role: TierAdmin,
	}); problem != nil {
		t.Fatalf("ChangeRole() problem = %#v", problem)
	}
	if deps.dao.creators[accountUserID] || len(deps.dao.owned) != 0 {
		t.Fatal("a change away from the user tier kept the workspace creator state")
	}
}
