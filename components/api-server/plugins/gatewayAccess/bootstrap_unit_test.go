package gatewayAccess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
)

// Verifies: GTW-ACC-19.01
func TestGrantRecordsPendingDefaultWorkspaceOnlyForUserTier(t *testing.T) {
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
			if deps.bootstrap.calls != 0 {
				t.Fatalf("the grant called AddMember %d times; it must answer without it", deps.bootstrap.calls)
			}
			membership, tracked := deps.dao.memberships["gateway-id:target"]
			if tracked != test.want {
				t.Fatalf("membership tracked = %v, want %v", tracked, test.want)
			}
			if test.want {
				if membership.status != DefaultWorkspacePending {
					t.Fatalf("membership status = %q, want pending", membership.status)
				}
				if item.DefaultWorkspace == nil || item.DefaultWorkspace.Status != DefaultWorkspacePending {
					t.Fatalf("grant default_workspace = %#v, want pending", item.DefaultWorkspace)
				}
			} else if item.DefaultWorkspace != nil {
				t.Fatalf("grant default_workspace = %#v, want none", item.DefaultWorkspace)
			}
			if item.Role != test.role {
				t.Fatalf("grant role = %q, want %q", item.Role, test.role)
			}
		})
	}
}

// Verifies: GTW-ACC-19.01, GTW-BOOT-10
func TestGrantWritesBindingWhenTheGatewayWouldRefuseAddMember(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	deps.bootstrap.problem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: "failed",
	}
	item, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser,
	})
	if problem != nil {
		t.Fatalf("Grant() problem = %#v, want success", problem)
	}
	if deps.bindings.currentRole("target", "gateway-id") != roles.RoleGatewayViewer {
		t.Fatal("binding was not written")
	}
	if item.DefaultWorkspace == nil || item.DefaultWorkspace.Status != DefaultWorkspacePending {
		t.Fatalf("grant default_workspace = %#v, want pending", item.DefaultWorkspace)
	}
}

func TestGrantCanSkipDefaultWorkspaceBootstrap(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	item, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser, SkipDefaultWorkspaceBootstrap: true,
	})
	if problem != nil {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if len(deps.dao.memberships) != 0 {
		t.Fatalf("memberships = %#v, want none tracked", deps.dao.memberships)
	}
	if deps.bindings.currentRole("target", "gateway-id") != roles.RoleGatewayViewer {
		t.Fatal("binding was not written when bootstrap was skipped")
	}
	if item.Role != TierUser || item.DefaultWorkspace != nil {
		t.Fatalf("grant = %#v, want user tier without default_workspace", item)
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

// Verifies: GTW-ACC-19.02
func TestChangeRoleToUserRecordsPendingDefaultWorkspace(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayAdmin)
	item, problem := deps.service.ChangeRole(context.Background(), "gateway-id", "owner", "target", TierUser)
	if problem != nil {
		t.Fatalf("ChangeRole() problem = %#v", problem)
	}
	if deps.bootstrap.calls != 0 {
		t.Fatalf("the role change called AddMember %d times; it must answer without it", deps.bootstrap.calls)
	}
	if item.DefaultWorkspace == nil || item.DefaultWorkspace.Status != DefaultWorkspacePending {
		t.Fatalf("role change default_workspace = %#v, want pending", item.DefaultWorkspace)
	}
	if _, err := deps.service.(*service).reconcileDefaultWorkspaces(context.Background()); err != nil {
		t.Fatalf("reconcileDefaultWorkspaces() error = %v", err)
	}
	if deps.bootstrap.input != expectedBootstrapInput("gateway-id") {
		t.Fatalf("bootstrap input = %#v", deps.bootstrap.input)
	}
	if got := deps.dao.memberships["gateway-id:target"].status; got != DefaultWorkspaceReady {
		t.Fatalf("membership status = %q, want ready", got)
	}
}

// Verifies: GTW-ACC-19.05
func TestChangeRoleAwayFromUserStopsTrackingDefaultWorkspace(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayViewer)
	deps.dao.memberships["gateway-id:target"] = &fakeMembership{status: DefaultWorkspaceFailed}
	deps.dao.roleName = roles.RoleGatewayAdmin
	if _, problem := deps.service.ChangeRole(context.Background(), "gateway-id", "owner", "target", TierAdmin); problem != nil {
		t.Fatalf("ChangeRole() problem = %#v", problem)
	}
	if _, tracked := deps.dao.memberships["gateway-id:target"]; tracked {
		t.Fatal("membership is still tracked after the change to admin")
	}
}

// Verifies: GTW-ACC-19.05, GTW-BOOT-05.02
func TestRevokeStopsTrackingDefaultWorkspace(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayViewer)
	deps.dao.memberships["gateway-id:target"] = &fakeMembership{status: DefaultWorkspacePending, due: true}
	if problem := deps.service.Revoke(context.Background(), "gateway-id", "owner", "target"); problem != nil {
		t.Fatalf("Revoke() problem = %#v", problem)
	}
	if _, tracked := deps.dao.memberships["gateway-id:target"]; tracked {
		t.Fatal("membership is still tracked after revoke")
	}
	if deps.bootstrap.calls != 0 {
		t.Fatal("revoke called the control plane")
	}
}

// Verifies: GTW-ACC-19.03
func TestDefaultWorkspaceWorkerAddsMemberAndMarksReady(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayViewer)
	deps.dao.memberships["gateway-id:target"] = &fakeMembership{status: DefaultWorkspacePending, due: true, correlationID: "op-1"}

	claimed, err := deps.service.(*service).reconcileDefaultWorkspaces(context.Background())
	if err != nil || claimed != 1 {
		t.Fatalf("reconcileDefaultWorkspaces() = %d, %v; want 1 claimed", claimed, err)
	}
	if deps.bootstrap.input != expectedBootstrapInput("gateway-id") {
		t.Fatalf("bootstrap input = %#v", deps.bootstrap.input)
	}
	if deps.bootstrap.correlationID != "op-1" {
		t.Fatalf("attempt correlation ID = %q, want the originating request's op-1", deps.bootstrap.correlationID)
	}
	membership := deps.dao.memberships["gateway-id:target"]
	if membership.status != DefaultWorkspaceReady || membership.attempts != 1 {
		t.Fatalf("membership = %#v, want ready after one attempt", membership)
	}
	if claimed, _ := deps.service.(*service).reconcileDefaultWorkspaces(context.Background()); claimed != 0 {
		t.Fatalf("a ready membership was claimed again: %d", claimed)
	}
}

// Verifies: GTW-ACC-19.04
func TestDefaultWorkspaceWorkerRecordsFailureAndRetries(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayViewer)
	deps.dao.memberships["gateway-id:target"] = &fakeMembership{status: DefaultWorkspacePending, due: true}
	deps.bootstrap.problem = &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: "The gateway is unavailable",
	}
	worker := deps.service.(*service)

	if _, err := worker.reconcileDefaultWorkspaces(context.Background()); err != nil {
		t.Fatalf("reconcileDefaultWorkspaces() error = %v", err)
	}
	membership := deps.dao.memberships["gateway-id:target"]
	if membership.status != DefaultWorkspaceFailed || membership.reason != "default_workspace_bootstrap_failed" ||
		membership.message != "The gateway is unavailable" || membership.attempts != 1 {
		t.Fatalf("membership = %#v, want failed with the reason after one attempt", membership)
	}
	if membership.retryAfter != defaultWorkspaceBootstrap.FirstRetry {
		t.Fatalf("retry after = %s, want %s", membership.retryAfter, defaultWorkspaceBootstrap.FirstRetry)
	}
	item, _ := deps.service.(*service).grantItem(context.Background(), "gateway-id", "target", accessViewer{})
	if item.DefaultWorkspace == nil || item.DefaultWorkspace.Status != DefaultWorkspaceFailed ||
		item.DefaultWorkspace.Reason != "default_workspace_bootstrap_failed" {
		t.Fatalf("item default_workspace = %#v, want failed with reason", item.DefaultWorkspace)
	}

	// The retry comes due; the gateway is up again.
	membership.due = true
	deps.bootstrap.problem = nil
	if _, err := worker.reconcileDefaultWorkspaces(context.Background()); err != nil {
		t.Fatalf("reconcileDefaultWorkspaces() error = %v", err)
	}
	if membership.status != DefaultWorkspaceReady || membership.attempts != 2 || membership.reason != "" {
		t.Fatalf("membership = %#v, want ready after the retry", membership)
	}
}

// Verifies: GTW-ACC-19.05
func TestDefaultWorkspaceWorkerDropsMembershipOfGrantThatLeftUserTier(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bindings.setRole("target", "gateway-id", roles.RoleGatewayAdmin)
	deps.dao.memberships["gateway-id:target"] = &fakeMembership{status: DefaultWorkspacePending, due: true}
	if _, err := deps.service.(*service).reconcileDefaultWorkspaces(context.Background()); err != nil {
		t.Fatalf("reconcileDefaultWorkspaces() error = %v", err)
	}
	if deps.bootstrap.calls != 0 {
		t.Fatal("AddMember ran for a grant that is no longer at the user tier")
	}
	if _, tracked := deps.dao.memberships["gateway-id:target"]; tracked {
		t.Fatal("membership is still tracked")
	}
}

// Verifies: GTW-ACC-19.04
func TestDefaultWorkspaceRetryBackoff(t *testing.T) {
	for attempts, want := range map[int]time.Duration{
		1: 2 * time.Second, 2: 4 * time.Second, 3: 8 * time.Second, 8: 256 * time.Second, 9: 5 * time.Minute, 40: 5 * time.Minute,
	} {
		if got := defaultWorkspaceRetryAfter(attempts); got != want {
			t.Errorf("defaultWorkspaceRetryAfter(%d) = %s, want %s", attempts, got, want)
		}
	}
}

func TestGrantDoesNotTrackDefaultWorkspaceForLegacyGateway(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer
	service := deps.service.(*service)
	service.gateways = unmarkedGatewayLookup{}

	item, problem := service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		Username: "target", Role: TierUser,
	})
	if problem != nil {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if len(deps.dao.memberships) != 0 || item.DefaultWorkspace != nil {
		t.Fatalf("memberships = %#v, item = %#v; want none tracked", deps.dao.memberships, item)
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
	if deps.bindings.currentRole("target", "gateway-id") != "" {
		t.Fatal("binding was written for a missing gateway")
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
	dao := &fakeAccessDao{memberships: map[string]*fakeMembership{}}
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
	// listViewer and getViewer record the viewer the service passed in.
	listViewer accessViewer
	getViewer  accessViewer
	// memberships holds the tracked default-workspace memberships by
	// "gateway:user". mu guards it: a worker pass attempts claims in parallel.
	mu          sync.Mutex
	memberships map[string]*fakeMembership
}

func (f *fakeAccessDao) list(_ context.Context, _ string, _ ListOptions, viewer accessViewer) ([]accessRow, int64, error) {
	f.listViewer = viewer
	return f.rows, int64(len(f.rows)), nil
}

func (f *fakeAccessDao) getForUser(_ context.Context, gatewayID, userID string, viewer accessViewer) (accessRow, bool, error) {
	f.getViewer = viewer
	row := accessRow{UserID: "target", Username: "target", RoleName: f.roleName}
	if membership, ok := f.memberships[gatewayID+":"+userID]; ok {
		row.DefaultWorkspaceStatus = strPtr(membership.status)
		row.DefaultWorkspaceReason = strPtr(membership.reason)
		row.DefaultWorkspaceMessage = strPtr(membership.message)
	}
	return row, true, nil
}

// fakeMembership is one tracked default-workspace membership. due tells
// whether a pass may claim it now.
type fakeMembership struct {
	status, reason, message, token, correlationID string
	attempts                                      int
	due                                           bool
	retryAfter                                    time.Duration
}

func (f *fakeAccessDao) enqueueDefaultWorkspace(_ context.Context, gatewayID, userID, correlationID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.memberships == nil {
		f.memberships = map[string]*fakeMembership{}
	}
	f.memberships[gatewayID+":"+userID] = &fakeMembership{status: DefaultWorkspacePending, due: true, correlationID: correlationID}
	return nil
}

func (f *fakeAccessDao) deleteDefaultWorkspace(_ context.Context, gatewayID, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.memberships, gatewayID+":"+userID)
	return nil
}

func (f *fakeAccessDao) claimDefaultWorkspaces(_ context.Context, limit int, _ time.Duration, token string) ([]defaultWorkspaceClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	claims := []defaultWorkspaceClaim{}
	for key, membership := range f.memberships {
		if len(claims) == limit || !membership.due || membership.status == DefaultWorkspaceReady {
			continue
		}
		gatewayID, userID, _ := strings.Cut(key, ":")
		membership.due, membership.token = false, token
		claims = append(claims, defaultWorkspaceClaim{
			ID: key, GatewayID: gatewayID, UserID: userID, Attempts: membership.attempts, CorrelationID: membership.correlationID,
		})
	}
	return claims, nil
}

func (f *fakeAccessDao) finishDefaultWorkspace(_ context.Context, id, token string, outcome defaultWorkspaceOutcome) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	membership, ok := f.memberships[id]
	if !ok || membership.token != token {
		return nil
	}
	membership.attempts++
	membership.token = ""
	if outcome.ready {
		membership.status, membership.reason, membership.message = DefaultWorkspaceReady, "", ""
		return nil
	}
	membership.status, membership.reason, membership.message = DefaultWorkspaceFailed, outcome.reason, outcome.message
	membership.retryAfter = outcome.retryAfter
	return nil
}

func (f *fakeAccessDao) dropClaimedDefaultWorkspace(_ context.Context, id, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if membership, ok := f.memberships[id]; ok && membership.token == token {
		delete(f.memberships, id)
	}
	return nil
}

func (f *fakeAccessDao) ownerUserIDs(_ context.Context, _ string) ([]string, error) {
	return []string{"owner"}, nil
}

func (f *fakeAccessDao) serviceAccountByClientID(_ context.Context, clientID string) (serviceAccountRow, bool, error) {
	f.lookups++
	row, found := f.serviceAccounts[clientID]
	return row, found, nil
}

type fakeBindingService struct {
	byUserGateway map[string]string
	// globalByUser holds global-scope roles (for example fleet:reader) by user.
	globalByUser map[string]string
}

func (f *fakeBindingService) currentRole(userID, gatewayID string) string {
	return f.byUserGateway[userID+":"+gatewayID]
}

func (f *fakeBindingService) setRole(userID, gatewayID, roleName string) {
	f.byUserGateway[userID+":"+gatewayID] = roleName
}

func (f *fakeBindingService) FindBindingsByUserID(_ context.Context, userID string) ([]rbac.BindingSummary, error) {
	summaries := []rbac.BindingSummary{}
	for key, roleName := range f.byUserGateway {
		bindingUser, gatewayID, _ := strings.Cut(key, ":")
		if bindingUser != userID {
			continue
		}
		summaries = append(summaries, rbac.BindingSummary{
			RoleName: roleName, Scope: roleBindings.ScopeGateway, GatewayID: strPtr(gatewayID),
		})
	}
	if roleName, ok := f.globalByUser[userID]; ok {
		summaries = append(summaries, rbac.BindingSummary{RoleName: roleName, Scope: roleBindings.ScopeGlobal})
	}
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
	if userID == "account-user" {
		return &users.User{Meta: api.Meta{ID: userID}, Username: rbac.PlatformServiceAccountUsernamePrefix + "fleet"}, nil
	}
	return &users.User{Meta: api.Meta{ID: userID}, Username: "target"}, nil
}

func (f *fakeUserDirectory) GetByUsername(_ context.Context, username string) (*users.User, *trexerrors.ServiceError) {
	return &users.User{Meta: api.Meta{ID: "target"}, Username: username}, nil
}

func (f *fakeUserDirectory) UpsertByUsername(_ context.Context, username string, _, _ *string) (string, error) {
	_ = username
	return "target", nil
}

type fakeBootstrapService struct {
	mu            sync.Mutex
	calls         int
	correlationID string
	input         defaultWorkspaceBootstrap.Input
	problem       *defaultWorkspaceBootstrap.APIError
	memberships   []defaultWorkspaceBootstrap.WorkspaceMembership
	workspaces    []string
	listProblem   *defaultWorkspaceBootstrap.APIError
}

type recordingGrantService struct {
	Service
	input GrantInput
}

func (f *recordingGrantService) Grant(_ context.Context, _ string, _ string, input GrantInput) (GrantItem, *APIError) {
	f.input = input
	return GrantItem{Role: input.Role}, nil
}

func (f *fakeBootstrapService) Bootstrap(ctx context.Context, input defaultWorkspaceBootstrap.Input) *defaultWorkspaceBootstrap.APIError {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.correlationID = logger.GetOperationID(ctx)
	f.input = input
	return f.problem
}

func (f *fakeBootstrapService) ListWorkspaceMemberships(_ context.Context, _ defaultWorkspaceBootstrap.Input) ([]defaultWorkspaceBootstrap.WorkspaceMembership, *defaultWorkspaceBootstrap.APIError) {
	return f.memberships, f.listProblem
}

func (f *fakeBootstrapService) ListWorkspaceVisibility(_ context.Context, _ defaultWorkspaceBootstrap.Input) (defaultWorkspaceBootstrap.WorkspaceVisibility, *defaultWorkspaceBootstrap.APIError) {
	return defaultWorkspaceBootstrap.WorkspaceVisibility{Workspaces: f.workspaces, Memberships: f.memberships}, f.listProblem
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

// Verifies: GTW-BOOT-08.03, GTW-ACC-19.03
func TestListReadyAccountWithDeletedDirectoryPeer(t *testing.T) {
	deps := newBootstrapTestDeps()
	rows := []accessRow{
		{
			UserID: "account", Username: "service-account", RoleName: roles.RoleGatewayViewer,
			ServiceAccountID: strPtr("psa"), ServiceAccountSubject: strPtr("psa-subject"),
			DefaultWorkspaceStatus: strPtr(DefaultWorkspaceReady),
		},
		{UserID: "gone", Username: "deleted-directory-user", RoleName: roles.RoleGatewayViewer},
	}
	deps.bootstrap.workspaces = []string{"default"}
	deps.bootstrap.memberships = []defaultWorkspaceBootstrap.WorkspaceMembership{{Workspace: "default", Subject: "psa-subject"}}
	for _, tc := range []struct {
		name       string
		rows       int
		visibility string
		workspaces []string
	}{
		{"stale grant hides memberships", 2, defaultWorkspaceBootstrap.VisibilityUnavailable, nil},
		{"revoked grant restores visibility", 1, defaultWorkspaceBootstrap.VisibilityAvailable, []string{"default"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps.dao.rows = rows[:tc.rows]
			items, summary, _, _, problem := deps.service.List(t.Context(), "gateway-id", "owner", ListOptions{})
			if problem != nil || len(items) != tc.rows {
				t.Fatalf("List: %v, %d items", problem, len(items))
			}
			account := items[0]
			if account.DefaultWorkspace == nil || account.DefaultWorkspace.Status != DefaultWorkspaceReady {
				t.Fatal("lost the tracked ready state")
			}
			if summary.Visibility.Status != tc.visibility || !slices.Equal(account.Workspaces, tc.workspaces) {
				t.Fatalf("visibility=%q, account workspaces=%v", summary.Visibility.Status, account.Workspaces)
			}
		})
	}
}
