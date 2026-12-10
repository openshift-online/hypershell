package gatewayAccess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

func TestGrantBootstrapsDefaultWorkspaceOnlyForUserTier(t *testing.T) {
	for _, test := range []struct {
		name string
		role string
		want bool
	}{
		{name: "user", role: TierUser, want: true},
		{name: "admin", role: TierAdmin, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			deps := newBootstrapTestDeps()
			deps.dao.roleName = tierToRoleName(test.role)
			item, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
				Username: "target", Role: test.role,
			})
			if problem != nil {
				t.Fatalf("Grant() problem = %#v", problem)
			}
			if called := deps.bootstrap.input != (defaultWorkspaceBootstrap.Input{}); called != test.want {
				t.Fatalf("bootstrap called = %v, want %v; input = %#v", called, test.want, deps.bootstrap.input)
			}
			if item.Role != test.role {
				t.Fatalf("grant role = %q, want %q", item.Role, test.role)
			}
		})
	}
}

func TestGrantDoesNotWriteBindingWhenDefaultWorkspaceBootstrapFails(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bootstrap.problem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: "failed",
	}
	_, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser,
	})
	if problem == nil || problem.Status != http.StatusServiceUnavailable || problem.Code != "default_workspace_bootstrap_failed" {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if deps.bindings.currentRole("target", "gateway-id") != "" {
		t.Fatal("binding was written after bootstrap failure")
	}
}

func TestGrantCanSkipDefaultWorkspaceBootstrap(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	deps.bootstrap.problem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: "failed",
	}
	item, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser, SkipDefaultWorkspaceBootstrap: true,
	})
	if problem != nil {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if deps.bootstrap.input != (defaultWorkspaceBootstrap.Input{}) {
		t.Fatalf("bootstrap input = %#v, want no call", deps.bootstrap.input)
	}
	if deps.bindings.currentRole("target", "gateway-id") != roles.RoleGatewayViewer {
		t.Fatal("binding was not written when bootstrap was skipped")
	}
	if item.Role != TierUser {
		t.Fatalf("grant role = %q, want %q", item.Role, TierUser)
	}
}

func TestGrantHandlerAcceptsDefaultWorkspaceBootstrapOptOut(t *testing.T) {
	service := &recordingGrantService{}
	request := httptest.NewRequest(http.MethodPost, "/gateways/gateway-id/access", strings.NewReader(`{
		"username": "target", "role": "user", "skip_default_workspace_bootstrap": true
	}`))
	request = mux.SetURLVars(request, map[string]string{"gateway_id": "gateway-id"})
	response := httptest.NewRecorder()

	NewHandler(service).Grant(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusCreated)
	}
	if !service.input.SkipDefaultWorkspaceBootstrap {
		t.Fatal("handler did not pass the default-workspace bootstrap opt-out to the service")
	}
}

func TestListEnrichesWorkspaceVisibilityForUserTiersOnly(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.rows = []accessRow{
		{UserID: "target", Username: "target", RoleName: roles.RoleGatewayViewer},
		{UserID: "other", Username: "other", RoleName: roles.RoleGatewayViewer},
		{UserID: "admin", Username: "admin", RoleName: roles.RoleGatewayAdmin},
	}
	deps.bootstrap.memberships = []defaultWorkspaceBootstrap.WorkspaceMembership{
		{Workspace: "default", Subject: "target-subject"},
		{Workspace: "billing", Subject: "target-subject"},
	}
	deps.bootstrap.workspaces = []string{"research", "billing", "default"}
	deps.directory.users = []DirectoryUser{
		{Username: "target", Subject: "target-subject"},
		{Username: "other", Subject: "other-subject"},
	}

	items, workspaces, _, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{})
	if problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	workspacesByUsername := make(map[string][]string, len(items))
	for _, item := range items {
		workspacesByUsername[item.Username] = item.Workspaces
	}
	if got := workspacesByUsername["target"]; !slices.Equal(got, []string{"billing", "default"}) {
		t.Fatalf("target workspaces = %#v, want billing and default", got)
	}
	if got := workspacesByUsername["other"]; len(got) != 0 {
		t.Fatalf("other workspaces = %#v, want none", got)
	}
	if got := workspacesByUsername["admin"]; len(got) != 0 {
		t.Fatalf("admin workspaces = %#v, want none", got)
	}
	if !slices.Equal(workspaces.Names, []string{"billing", "default", "research"}) {
		t.Fatalf("workspaces = %#v, want billing, default, and research", workspaces.Names)
	}
	if workspaces.Visibility.Status != defaultWorkspaceBootstrap.VisibilityAvailable {
		t.Fatalf("visibility = %#v, want available", workspaces.Visibility)
	}
}

func TestListShowsAccessRowsWhenWorkspaceLookupFails(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.rows = []accessRow{
		{UserID: "owner", Username: "owner", RoleName: roles.RoleGatewayOwner},
		{UserID: "target", Username: "target", RoleName: roles.RoleGatewayViewer},
	}
	deps.directory.users = []DirectoryUser{{Username: "target", Subject: "target-subject"}}
	deps.bootstrap.listProblem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "workspace_visibility_unavailable",
		Message: "HyperShell could not connect to the OpenShell gateway to read workspace memberships.",
	}

	items, workspaces, total, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{Page: 1, Size: 20})
	if problem != nil {
		t.Fatalf("List() problem = %#v, want rows with unavailable workspace data", problem)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total = %d, items = %d, want 2 and 2", total, len(items))
	}
	for _, item := range items {
		if item.Workspaces == nil || len(item.Workspaces) != 0 {
			t.Fatalf("%s workspaces = %#v, want an empty placeholder", item.Username, item.Workspaces)
		}
	}
	if workspaces.Visibility.Status != defaultWorkspaceBootstrap.VisibilityUnavailable ||
		workspaces.Visibility.Code != "workspace_visibility_unavailable" ||
		workspaces.Visibility.Message != "HyperShell could not connect to the OpenShell gateway to read workspace memberships." ||
		len(workspaces.Names) != 0 {
		t.Fatalf("workspaces = %#v, want unavailable with the lookup reason", workspaces)
	}
}

func TestListWithWorkspaceFilterFailsWhenWorkspaceLookupFails(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.rows = []accessRow{{UserID: "target", Username: "target", RoleName: roles.RoleGatewayViewer}}
	deps.directory.users = []DirectoryUser{{Username: "target", Subject: "target-subject"}}
	deps.bootstrap.listProblem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "workspace_visibility_unavailable", Message: "unavailable",
	}

	_, _, _, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{Page: 1, Size: 20, Workspace: "billing"})
	if problem == nil || problem.Status != http.StatusServiceUnavailable {
		t.Fatalf("List() problem = %#v, want a retryable error for a filtered request", problem)
	}
}

func TestListStillFailsWhenWorkspaceLookupHasInternalError(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.rows = []accessRow{{UserID: "target", Username: "target", RoleName: roles.RoleGatewayViewer}}
	deps.directory.users = []DirectoryUser{{Username: "target", Subject: "target-subject"}}
	deps.bootstrap.listProblem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusBadRequest, Code: "default_workspace_bootstrap_invalid", Message: "invalid",
	}

	_, _, _, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{Page: 1, Size: 20})
	if problem == nil {
		t.Fatal("List() problem = nil, want the non-retryable lookup error")
	}
}

func TestListFiltersByWorkspaceAndKeepsAdminScope(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.rows = []accessRow{
		{UserID: "target", Username: "target", RoleName: roles.RoleGatewayViewer},
		{UserID: "other", Username: "other", RoleName: roles.RoleGatewayViewer},
		{UserID: "admin", Username: "admin", RoleName: roles.RoleGatewayAdmin},
	}
	deps.bootstrap.memberships = []defaultWorkspaceBootstrap.WorkspaceMembership{
		{Workspace: "billing", Subject: "target-subject"},
		{Workspace: "default", Subject: "other-subject"},
	}
	deps.bootstrap.workspaces = []string{"default", "billing"}
	deps.directory.users = []DirectoryUser{
		{Username: "target", Subject: "target-subject"},
		{Username: "other", Subject: "other-subject"},
	}

	items, _, total, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{
		Page: 1, Size: 20, Workspace: "billing",
	})
	if problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	usernames := make([]string, 0, len(items))
	for _, item := range items {
		usernames = append(usernames, item.Username)
	}
	if !slices.Equal(usernames, []string{"target", "admin"}) {
		t.Fatalf("filtered usernames = %#v, want target and admin", usernames)
	}
	if total != 2 {
		t.Fatalf("total = %d, want 2", total)
	}
}

func TestChangeRoleToUserBootstrapsDefaultWorkspace(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayAdmin)
	if _, problem := deps.service.ChangeRole(context.Background(), "gateway-id", "owner", "target", ChangeRoleInput{Role: TierUser}); problem != nil {
		t.Fatalf("ChangeRole() problem = %#v", problem)
	}
	if deps.bootstrap.input != expectedBootstrapInput("gateway-id") {
		t.Fatalf("bootstrap input = %#v", deps.bootstrap.input)
	}
}

func TestGrantSkipsDefaultWorkspaceBootstrapForLegacyGateway(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	deps.bootstrap.problem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: "failed",
	}
	service := deps.service.(*service)
	service.gateways = unmarkedGatewayLookup{}

	item, problem := service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser,
	})
	if problem != nil {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if deps.bootstrap.input != (defaultWorkspaceBootstrap.Input{}) {
		t.Fatalf("bootstrap input = %#v, want no call", deps.bootstrap.input)
	}
	if deps.bindings.currentRole("target", "gateway-id") != roles.RoleGatewayViewer || item.Role != TierUser {
		t.Fatalf("grant did not succeed for legacy gateway: item = %#v", item)
	}
}

func TestGrantMapsMissingGatewayToNotFound(t *testing.T) {
	deps := newBootstrapTestDeps()
	service := deps.service.(*service)
	service.gateways = missingGatewayLookup{}

	_, problem := service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser,
	})
	if problem == nil || problem.Status != http.StatusNotFound {
		t.Fatalf("Grant() problem = %#v, want not found", problem)
	}
}

type bootstrapTestDeps struct {
	service   Service
	dao       *fakeAccessDao
	bindings  *fakeBindingService
	bootstrap *fakeBootstrapService
	directory *fakeDirectoryResolver
}

func newBootstrapTestDeps() *bootstrapTestDeps {
	dao := &fakeAccessDao{}
	bindings := &fakeBindingService{byUserGateway: map[string]string{
		"owner:gateway-id": roles.RoleGatewayOwner,
	}}
	bootstrap := &fakeBootstrapService{}
	directory := fakeDirectoryResolver{}
	service := NewService(
		dao, bindings, &fakeUserDirectory{}, &directory,
		db.NewNoOpLockFactory(), fakeGatewayLookup{}, bootstrap,
	)
	return &bootstrapTestDeps{service: service, dao: dao, bindings: bindings, bootstrap: bootstrap, directory: &directory}
}

func expectedBootstrapInput(gatewayID string) defaultWorkspaceBootstrap.Input {
	return defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", GatewayClusterID: "aws-spoke",
		Issuer: "https://issuer.example/realms/hypershell", GatewayClientID: "gateway-client", Subject: "target-subject",
		SubjectType: defaultWorkspaceBootstrap.SubjectTypeUser, Role: "user",
	}
}

type fakeAccessDao struct {
	roleName        string
	rows            []accessRow
	serviceAccounts map[string]serviceAccountRow
	lookups         int
	creators        map[string]bool
	owned           []OwnedWorkspace
	// listViewer and getViewer record the viewer the service passed in.
	listViewer accessViewer
	getViewer  accessViewer
}

func (f *fakeAccessDao) list(_ context.Context, _ string, _ ListOptions, viewer accessViewer) ([]accessRow, int64, error) {
	f.listViewer = viewer
	return f.rows, int64(len(f.rows)), nil
}

func (f *fakeAccessDao) getForUser(_ context.Context, _, userID string, viewer accessViewer) (accessRow, bool, error) {
	f.getViewer = viewer
	return accessRow{UserID: userID, Username: userID, RoleName: f.roleName}, true, nil
}

func (f *fakeAccessDao) ownerUserIDs(_ context.Context, _ string) ([]string, error) {
	return []string{"owner"}, nil
}

func (f *fakeAccessDao) serviceAccountByClientID(_ context.Context, clientID string) (serviceAccountRow, bool, error) {
	f.lookups++
	row, found := f.serviceAccounts[clientID]
	return row, found, nil
}

func (f *fakeAccessDao) workspaceCreatorGrant(_ context.Context, _, userID string) (bool, error) {
	return f.creators[userID], nil
}

func (f *fakeAccessDao) workspaceCreators(_ context.Context, _ string) (map[string]bool, error) {
	return f.creators, nil
}

func (f *fakeAccessDao) setWorkspaceCreator(_ context.Context, _, userID string) error {
	if f.creators == nil {
		f.creators = map[string]bool{}
	}
	f.creators[userID] = true
	return nil
}

func (f *fakeAccessDao) clearWorkspaceCreator(_ context.Context, _, userID string) error {
	delete(f.creators, userID)
	kept := make([]OwnedWorkspace, 0, len(f.owned))
	for _, owned := range f.owned {
		if owned.UserID != userID {
			kept = append(kept, owned)
		}
	}
	f.owned = kept
	return nil
}

func (f *fakeAccessDao) ownedWorkspaceByUser(_ context.Context, _, userID string) ([]OwnedWorkspace, error) {
	out := []OwnedWorkspace{}
	for _, owned := range f.owned {
		if owned.UserID == userID {
			out = append(out, owned)
		}
	}
	return out, nil
}

func (f *fakeAccessDao) ownedWorkspaceByName(_ context.Context, _, workspace string) (OwnedWorkspace, bool, error) {
	for _, owned := range f.owned {
		if owned.Workspace == workspace {
			return owned, true, nil
		}
	}
	return OwnedWorkspace{}, false, nil
}

func (f *fakeAccessDao) recordOwnedWorkspace(_ context.Context, gatewayID, userID, workspace string) (OwnedWorkspace, error) {
	owned := OwnedWorkspace{GatewayID: gatewayID, UserID: userID, Workspace: workspace}
	f.owned = append(f.owned, owned)
	return owned, nil
}

type fakeBindingService struct {
	byUserGateway map[string]string
}

func (f *fakeBindingService) currentRole(userID, gatewayID string) string {
	return f.byUserGateway[userID+":"+gatewayID]
}

func (f *fakeBindingService) setRole(userID, gatewayID, roleName string) {
	f.byUserGateway[userID+":"+gatewayID] = roleName
}

func (f *fakeBindingService) FindBindingsByUserID(_ context.Context, userID string) ([]rbac.BindingSummary, error) {
	rolesByName := map[string]string{}
	for _, roleName := range f.byUserGateway {
		rolesByName[roleName] = roleName
	}
	summaries := make([]rbac.BindingSummary, 0, len(rolesByName))
	for roleName := range rolesByName {
		summaries = append(summaries, rbac.BindingSummary{
			RoleName: roleName, Scope: roleBindings.ScopeGateway, GatewayID: strPtr("gateway-id"),
		})
	}
	_ = userID
	return summaries, nil
}

func (f *fakeBindingService) SetGatewayRole(_ context.Context, userID, gatewayID, roleName string) (*roleBindings.RoleBinding, *trexerrors.ServiceError) {
	f.setRole(userID, gatewayID, roleName)
	return nil, nil
}

func (f *fakeBindingService) RevokeGatewayAccess(_ context.Context, userID, gatewayID string) (int, *trexerrors.ServiceError) {
	role := f.currentRole(userID, gatewayID)
	delete(f.byUserGateway, userID+":"+gatewayID)
	if role == "" {
		return 0, nil
	}
	return 1, nil
}

type fakeUserDirectory struct{}

func (f *fakeUserDirectory) Get(_ context.Context, userID string) (*users.User, *trexerrors.ServiceError) {
	return &users.User{Meta: api.Meta{ID: userID}, Username: "target"}, nil
}

func (f *fakeUserDirectory) UpsertByUsername(_ context.Context, username string, _, _ *string) (string, error) {
	_ = username
	return "target", nil
}

type fakeBootstrapService struct {
	input            defaultWorkspaceBootstrap.Input
	createdWorkspace string
	createCalls      int
	createProblem    *defaultWorkspaceBootstrap.APIError
	problem          *defaultWorkspaceBootstrap.APIError
	memberships      []defaultWorkspaceBootstrap.WorkspaceMembership
	workspaces       []string
	listProblem      *defaultWorkspaceBootstrap.APIError
}

type recordingGrantService struct {
	Service
	input GrantInput
}

func (f *recordingGrantService) Grant(_ context.Context, _ string, _ string, input GrantInput) (GrantItem, *APIError) {
	f.input = input
	return GrantItem{Role: input.Role}, nil
}

func (f *fakeBootstrapService) Bootstrap(_ context.Context, input defaultWorkspaceBootstrap.Input) *defaultWorkspaceBootstrap.APIError {
	f.input = input
	return f.problem
}

func (f *fakeBootstrapService) ListWorkspaceMemberships(_ context.Context, _ defaultWorkspaceBootstrap.Input) ([]defaultWorkspaceBootstrap.WorkspaceMembership, *defaultWorkspaceBootstrap.APIError) {
	return f.memberships, f.listProblem
}

func (f *fakeBootstrapService) ListWorkspaceVisibility(_ context.Context, _ defaultWorkspaceBootstrap.Input) (defaultWorkspaceBootstrap.WorkspaceVisibility, *defaultWorkspaceBootstrap.APIError) {
	return defaultWorkspaceBootstrap.WorkspaceVisibility{Workspaces: f.workspaces, Memberships: f.memberships}, f.listProblem
}

func (f *fakeBootstrapService) EnsureOwnedWorkspace(_ context.Context, input defaultWorkspaceBootstrap.Input, workspace string) *defaultWorkspaceBootstrap.APIError {
	f.input = input
	f.createdWorkspace = workspace
	f.createCalls++
	return f.createProblem
}

type fakeDirectoryResolver struct {
	users []DirectoryUser
}

func (f fakeDirectoryResolver) Resolve(_ context.Context, _ string) (DirectoryUser, bool, error) {
	return DirectoryUser{
		Username: "target", Name: "Directory User", Email: "target@example.com",
		Subject: "target-subject",
	}, true, nil
}

func (f fakeDirectoryResolver) Search(_ context.Context, _ string, _ int) ([]DirectoryUser, error) {
	return nil, nil
}

func (f fakeDirectoryResolver) ResolveMany(_ context.Context, _ []string) ([]DirectoryUser, error) {
	if len(f.users) > 0 {
		return f.users, nil
	}
	return []DirectoryUser{{Username: "target", Subject: "target-subject"}}, nil
}

type fakeGatewayLookup struct{}

func (f fakeGatewayLookup) Get(context.Context, string) (*gateways.Gateway, *trexerrors.ServiceError) {
	oidc := `{"issuer":"https://issuer.example/realms/hypershell","client_id":"gateway-client","audience":"gateway-client"}`
	route := "grpcs://gateway.example:443"
	conditions := `[{"type":"DefaultWorkspaceBootstrapReady","condition_status":"Complete"}]`
	return &gateways.Gateway{
		ClusterId: "aws-spoke", Namespace: "gateway-namespace", Oidc: &oidc, RouteAddress: &route,
		ProvisioningConditions: &conditions,
	}, nil
}

type unmarkedGatewayLookup struct{}

func (f unmarkedGatewayLookup) Get(context.Context, string) (*gateways.Gateway, *trexerrors.ServiceError) {
	oidc := `{"issuer":"https://issuer.example/realms/hypershell","client_id":"gateway-client","audience":"gateway-client"}`
	route := "grpcs://gateway.example:443"
	return &gateways.Gateway{Namespace: "gateway-namespace", Oidc: &oidc, RouteAddress: &route}, nil
}

type missingGatewayLookup struct{}

func (f missingGatewayLookup) Get(context.Context, string) (*gateways.Gateway, *trexerrors.ServiceError) {
	return nil, trexerrors.New(trexerrors.ErrorNotFound, "gateway not found")
}

func strPtr(value string) *string { return &value }
