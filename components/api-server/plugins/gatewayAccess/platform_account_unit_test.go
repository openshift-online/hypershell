package gatewayAccess

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
)

type fakeAccountDirectory struct {
	accounts map[string]rbac.PlatformAccountIdentity
	err      error
}

func (f fakeAccountDirectory) ByAccountID(_ context.Context, accountID string) (rbac.PlatformAccountIdentity, bool, error) {
	identity, found := f.accounts[accountID]
	return identity, found, f.err
}

func (f fakeAccountDirectory) ByUserID(_ context.Context, userID string) (rbac.PlatformAccountIdentity, bool, error) {
	for _, identity := range f.accounts {
		if identity.UserID == userID {
			return identity, true, f.err
		}
	}
	return rbac.PlatformAccountIdentity{}, false, f.err
}

func registerAccounts(t *testing.T, directory rbac.PlatformAccountDirectory) {
	t.Helper()
	previous := rbac.PlatformAccounts()
	rbac.RegisterPlatformAccountDirectory(directory)
	t.Cleanup(func() { rbac.RegisterPlatformAccountDirectory(previous) })
}

func oneAccount(active bool) fakeAccountDirectory {
	return fakeAccountDirectory{accounts: map[string]rbac.PlatformAccountIdentity{
		"account-1": {AccountID: "account-1", UserID: "account-user", Subject: "account-subject", Active: active},
	}}
}

// Verifies: PLAT-PSA-10.01, GTW-ACC-19.03
func TestGrantByServiceAccountIDBootstrapsDefaultWorkspaceAsServiceAccount(t *testing.T) {
	registerAccounts(t, oneAccount(true))
	deps := newBootstrapTestDeps()
	deps.dao.roleName = roles.RoleGatewayViewer

	_, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{
		ServiceAccountID: "account-1", Role: TierUser,
	})
	if problem != nil {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if got := deps.bindings.currentRole("account-user", "gateway-id"); got != roles.RoleGatewayViewer {
		t.Errorf("binding role of the account user = %q, want %q", got, roles.RoleGatewayViewer)
	}
	if _, err := deps.service.(*service).reconcileDefaultWorkspaces(context.Background()); err != nil {
		t.Fatalf("reconcileDefaultWorkspaces() error = %v", err)
	}
	if got := deps.bootstrap.input.Subject; got != "account-subject" {
		t.Errorf("bootstrap subject = %q, want the account subject", got)
	}
	if got := deps.bootstrap.input.SubjectType; got != defaultWorkspaceBootstrap.SubjectTypeServiceAccount {
		t.Errorf("bootstrap subject type = %q, want service account", got)
	}
	if got := deps.dao.memberships["gateway-id:account-user"].status; got != DefaultWorkspaceReady {
		t.Errorf("membership status = %q, want ready", got)
	}
}

func TestGrantByServiceAccountIDRefusals(t *testing.T) {
	for _, test := range []struct {
		name      string
		directory rbac.PlatformAccountDirectory
		input     GrantInput
		status    int
	}{
		{name: "unknown account", directory: oneAccount(true), input: GrantInput{ServiceAccountID: "missing", Role: TierUser}, status: http.StatusNotFound},
		{name: "disabled account", directory: oneAccount(false), input: GrantInput{ServiceAccountID: "account-1", Role: TierUser}, status: http.StatusConflict},
		{name: "both targets", directory: oneAccount(true), input: GrantInput{ServiceAccountID: "account-1", Username: "target", Role: TierUser}, status: http.StatusBadRequest},
		{name: "no target", directory: oneAccount(true), input: GrantInput{Role: TierUser}, status: http.StatusBadRequest},
		{name: "accounts not available", directory: nil, input: GrantInput{ServiceAccountID: "account-1", Role: TierUser}, status: http.StatusServiceUnavailable},
		{name: "lookup failure", directory: fakeAccountDirectory{err: errors.New("database down")}, input: GrantInput{ServiceAccountID: "account-1", Role: TierUser}, status: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			registerAccounts(t, test.directory)
			deps := newBootstrapTestDeps()
			_, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", test.input)
			if problem == nil || problem.Status != test.status {
				t.Fatalf("Grant() problem = %#v, want status %d", problem, test.status)
			}
			if got := deps.bindings.currentRole("account-user", "gateway-id"); got != "" {
				t.Fatalf("a refused grant wrote the binding %q", got)
			}
		})
	}
}

// The realm directory holds no service accounts, so the list takes the account
// subject from the account record, which the list query reads (GTW-ACC-17).
func TestListResolvesWorkspacesOfServiceAccountGrant(t *testing.T) {
	registerAccounts(t, oneAccount(true))
	deps := newBootstrapTestDeps()
	accountID := "account-1"
	accountSubject := "account-subject"
	deps.dao.rows = []accessRow{
		{UserID: "account-user", Username: "service-account-hs-psa-1", RoleName: roles.RoleGatewayViewer, ServiceAccountID: &accountID, ServiceAccountSubject: &accountSubject},
		{UserID: "target", Username: "target", RoleName: roles.RoleGatewayViewer},
	}
	deps.bootstrap.memberships = []defaultWorkspaceBootstrap.WorkspaceMembership{
		{Workspace: "default", Subject: "account-subject"},
	}
	// Only the human user is in the realm directory.
	deps.directory.users = []DirectoryUser{{Username: "target", Subject: "target-subject"}}

	items, _, _, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{})
	if problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	for _, item := range items {
		if item.Username != "service-account-hs-psa-1" {
			continue
		}
		if item.ServiceAccountID == nil || *item.ServiceAccountID != accountID {
			t.Errorf("service_account_id = %v, want %q", item.ServiceAccountID, accountID)
		}
		if !slices.Equal(item.Workspaces, []string{"default"}) {
			t.Errorf("workspaces = %v, want default", item.Workspaces)
		}
		return
	}
	t.Fatal("the service account grant is missing from the list")
}

// An account row whose subject cannot be resolved must not take down the
// whole list: the rows are still correct, so the list is returned with the
// workspace data marked unavailable (GTW-BOOT-08.03).
func TestListMarksWorkspacesUnavailableWhenServiceAccountSubjectIsUnknown(t *testing.T) {
	registerAccounts(t, fakeAccountDirectory{})
	deps := newBootstrapTestDeps()
	accountID := "gone"
	deps.dao.rows = []accessRow{
		{UserID: "account-user", Username: "service-account-hs-psa-1", RoleName: roles.RoleGatewayViewer, ServiceAccountID: &accountID},
	}
	items, workspaces, _, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{})
	if problem != nil {
		t.Fatalf("List() problem = %#v, want the rows with workspaces unavailable", problem)
	}
	if len(items) != 1 || len(items[0].Workspaces) != 0 {
		t.Fatalf("List() items = %#v, want one row with no workspaces", items)
	}
	if workspaces.Visibility.Status != defaultWorkspaceBootstrap.VisibilityUnavailable {
		t.Fatalf("List() visibility = %#v, want unavailable", workspaces.Visibility)
	}

	// A workspace filter cannot be answered without workspace data.
	_, _, _, _, problem = deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{Workspace: "default"})
	if problem == nil || problem.Status != http.StatusServiceUnavailable {
		t.Fatalf("filtered List() problem = %#v, want 503", problem)
	}
}
