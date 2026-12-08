package gatewayAccess_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayAccess"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// fakeDirectory is an in-memory Keycloak realm directory keyed by lowercased
// username, standing in for the control-plane projection (GTW-ACC-09).
type fakeDirectory struct {
	users map[string]gatewayAccess.DirectoryUser
}

func (f fakeDirectory) Resolve(_ context.Context, username string) (gatewayAccess.DirectoryUser, bool, error) {
	u, ok := f.users[strings.ToLower(username)]
	return u, ok, nil
}

func (f fakeDirectory) ResolveMany(_ context.Context, usernames []string) ([]gatewayAccess.DirectoryUser, error) {
	out := make([]gatewayAccess.DirectoryUser, 0, len(usernames))
	for _, username := range usernames {
		if user, ok := f.users[strings.ToLower(username)]; ok {
			out = append(out, user)
		}
	}
	return out, nil
}

func (f fakeDirectory) Search(_ context.Context, query string, _ int) ([]gatewayAccess.DirectoryUser, error) {
	q := strings.ToLower(query)
	out := []gatewayAccess.DirectoryUser{}
	for _, u := range f.users {
		if q == "" || strings.Contains(strings.ToLower(u.Username), q) || strings.Contains(strings.ToLower(u.Name), q) {
			out = append(out, u)
		}
	}
	return out, nil
}

func realm(users ...gatewayAccess.DirectoryUser) fakeDirectory {
	m := map[string]gatewayAccess.DirectoryUser{}
	for _, u := range users {
		m[strings.ToLower(u.Username)] = u
	}
	return fakeDirectory{users: m}
}

type fakeGatewayLookup struct{}

func (f fakeGatewayLookup) Get(context.Context, string) (*gateways.Gateway, *trexerrors.ServiceError) {
	oidc := `{"issuer":"https://issuer.example/realms/hypershell","client_id":"gateway-client","audience":"gateway-client"}`
	route := "grpcs://gateway.example:443"
	conditions := `[{"type":"DefaultWorkspaceBootstrapReady","condition_status":"Complete"}]`
	return &gateways.Gateway{Namespace: "gateway-namespace", Oidc: &oidc, RouteAddress: &route, ProvisioningConditions: &conditions}, nil
}

// fakeDefaultWorkspaceBootstrap stands in for the control-plane workspace
// provisioner. It records the owned-workspace creates so a test can assert what
// the facade asked the gateway to do (GTW-ACC-17).
type fakeDefaultWorkspaceBootstrap struct {
	createProblem *defaultWorkspaceBootstrap.APIError
}

func (f fakeDefaultWorkspaceBootstrap) Bootstrap(context.Context, defaultWorkspaceBootstrap.Input) *defaultWorkspaceBootstrap.APIError {
	return nil
}

func (f fakeDefaultWorkspaceBootstrap) EnsureOwnedWorkspace(_ context.Context, input defaultWorkspaceBootstrap.Input, workspace string) *defaultWorkspaceBootstrap.APIError {
	recordedWorkspaceCreates.mu.Lock()
	defer recordedWorkspaceCreates.mu.Unlock()
	recordedWorkspaceCreates.creates = append(recordedWorkspaceCreates.creates, recordedWorkspaceCreate{
		GatewayID: input.GatewayID, Subject: input.Subject, Workspace: workspace,
	})
	return f.createProblem
}

func (f fakeDefaultWorkspaceBootstrap) ListWorkspaceMemberships(context.Context, defaultWorkspaceBootstrap.Input) ([]defaultWorkspaceBootstrap.WorkspaceMembership, *defaultWorkspaceBootstrap.APIError) {
	return nil, nil
}

func (f fakeDefaultWorkspaceBootstrap) ListWorkspaceVisibility(context.Context, defaultWorkspaceBootstrap.Input) (defaultWorkspaceBootstrap.WorkspaceVisibility, *defaultWorkspaceBootstrap.APIError) {
	return defaultWorkspaceBootstrap.WorkspaceVisibility{}, nil
}

// recordedWorkspaceCreate is one EnsureOwnedWorkspace call the facade made.
type recordedWorkspaceCreate struct {
	GatewayID string
	Subject   string
	Workspace string
}

type workspaceCreateRecorder struct {
	mu      sync.Mutex
	creates []recordedWorkspaceCreate
}

var recordedWorkspaceCreates = &workspaceCreateRecorder{}

func (r *workspaceCreateRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.creates = nil
}

func (r *workspaceCreateRecorder) snapshot() []recordedWorkspaceCreate {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedWorkspaceCreate(nil), r.creates...)
}

func withDefaultWorkspaceBootstrap() func() {
	gatewayAccess.SetGatewayLookupForTest(fakeGatewayLookup{})
	gatewayAccess.SetDefaultWorkspaceBootstrapForTest(fakeDefaultWorkspaceBootstrap{})
	return func() {
		gatewayAccess.SetGatewayLookupForTest(nil)
		gatewayAccess.SetDefaultWorkspaceBootstrapForTest(nil)
	}
}

func rbService() roleBindings.RoleBindingService {
	return roleBindings.Service(&environments.Environment().Services)
}
func userService() users.UserService {
	return users.Service(&environments.Environment().Services)
}

// seed provisions a user and gives them roleName on gatewayID, returning the
// user's id. It uses the service's convergence path (no caller authz).
func seed(t *testing.T, gatewayID, username, roleName string) string {
	t.Helper()
	uid, err := userService().UpsertByUsername(context.Background(), strings.ToLower(username), nil, nil)
	Expect(err).NotTo(HaveOccurred())
	_, serr := rbService().SetGatewayRole(context.Background(), uid, gatewayID, roleName)
	Expect(serr).To(BeNil())
	return uid
}

// accessSvc returns the real facade service with a fake directory installed.
func accessSvc(dir gatewayAccess.DirectoryResolver) gatewayAccess.Service {
	gatewayAccess.SetDirectoryResolver(dir)
	return gatewayAccess.ServiceFrom(&environments.Environment().Services)
}

// Verifies: GTW-ACC-03.01
func TestAccessList_EnrichedTiers(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-list-enriched"

	owner := seed(t, gw, "first-owner", roles.RoleGatewayOwner)
	seed(t, gw, "second-owner", roles.RoleGatewayOwner)
	seed(t, gw, "an-admin", roles.RoleGatewayAdmin)
	seed(t, gw, "viewer-one", roles.RoleGatewayViewer)
	seed(t, gw, "viewer-two", roles.RoleGatewayViewer)

	svc := accessSvc(realm(
		gatewayAccess.DirectoryUser{Username: "viewer-one", Subject: "sub-viewer-one"},
		gatewayAccess.DirectoryUser{Username: "viewer-two", Subject: "sub-viewer-two"},
	))
	items, _, total, caps, aerr := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	Expect(aerr).To(BeNil())
	Expect(total).To(Equal(int64(5)))
	Expect(items).To(HaveLen(5))

	tiers := map[string]int{}
	for _, it := range items {
		tiers[it.Role]++
	}
	Expect(tiers[gatewayAccess.TierOwner]).To(Equal(2))
	Expect(tiers[gatewayAccess.TierAdmin]).To(Equal(1))
	Expect(tiers[gatewayAccess.TierUser]).To(Equal(2))

	// Caller is an owner.
	Expect(caps.CallerRole).To(Equal(gatewayAccess.TierOwner))
	Expect(caps.CanManageAccess).To(BeTrue())
	Expect(caps.CanManageOwners).To(BeTrue())
}

// Verifies: GTW-ACC-03.02
func TestAccessList_FilterByRoleAndSearch(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-list-filter"

	owner := seed(t, gw, "owner-ff", roles.RoleGatewayOwner)
	seed(t, gw, "alice-user", roles.RoleGatewayViewer)
	seed(t, gw, "bob-user", roles.RoleGatewayViewer)
	seed(t, gw, "alice-admin", roles.RoleGatewayAdmin)

	svc := accessSvc(realm(
		gatewayAccess.DirectoryUser{Username: "alice-user", Subject: "sub-alice-user"},
	))
	items, _, _, _, aerr := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50, Role: gatewayAccess.TierUser, Search: "ali"})
	Expect(aerr).To(BeNil())
	Expect(items).To(HaveLen(1))
	Expect(items[0].Username).To(Equal("alice-user"))
	Expect(items[0].Role).To(Equal(gatewayAccess.TierUser))
}

// Verifies: GTW-ACC-04.02
func TestGrant_NeverSignedInUserPreProvisions(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-grant-newuser"
	owner := seed(t, gw, "owner-np", roles.RoleGatewayOwner)

	dir := realm(gatewayAccess.DirectoryUser{Username: "dana", Name: "Dana Scully", Email: "dana@example.com", Subject: "sub-dana"})
	svc := accessSvc(dir)

	item, aerr := svc.Grant(context.Background(), gw, owner, gatewayAccess.GrantInput{Username: "dana", Role: gatewayAccess.TierUser})
	Expect(aerr).To(BeNil())
	Expect(item.Role).To(Equal(gatewayAccess.TierUser))
	Expect(item.Username).To(Equal("dana"))

	// A HyperShell user record was pre-provisioned from the directory.
	u, uerr := userService().GetByUsername(context.Background(), "dana")
	Expect(uerr).To(BeNil())
	Expect(u.Name).NotTo(BeNil())
	Expect(*u.Name).To(Equal("Dana Scully"))
}

// Verifies: GTW-ACC-04.06
func TestGrant_UnknownRealmUserRejected(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-grant-ghost"
	owner := seed(t, gw, "owner-gh", roles.RoleGatewayOwner)

	svc := accessSvc(realm()) // empty realm
	_, aerr := svc.Grant(context.Background(), gw, owner, gatewayAccess.GrantInput{Username: "ghost", Role: gatewayAccess.TierUser})
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusNotFound))

	// No user record pre-provisioned.
	_, uerr := userService().GetByUsername(context.Background(), "ghost")
	Expect(uerr).NotTo(BeNil())
}

// Verifies: GTW-ACC-04.04, SEC-RBAC-06.04
func TestGrant_AdminCannotAssignOwner(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-admin-noowner"
	seed(t, gw, "owner-ao", roles.RoleGatewayOwner)
	admin := seed(t, gw, "admin-ao", roles.RoleGatewayAdmin)

	dir := realm(gatewayAccess.DirectoryUser{Username: "erin", Name: "Erin"})
	svc := accessSvc(dir)
	_, aerr := svc.Grant(context.Background(), gw, admin, gatewayAccess.GrantInput{Username: "erin", Role: gatewayAccess.TierOwner})
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))
}

// Verifies: GTW-ACC-08.02
func TestGrant_AdminCanGrantUser(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-admin-grants"
	seed(t, gw, "owner-ag", roles.RoleGatewayOwner)
	admin := seed(t, gw, "admin-ag", roles.RoleGatewayAdmin)

	dir := realm(gatewayAccess.DirectoryUser{Username: "dee", Name: "Dee"})
	svc := accessSvc(dir)
	item, aerr := svc.Grant(context.Background(), gw, admin, gatewayAccess.GrantInput{Username: "dee", Role: gatewayAccess.TierUser})
	Expect(aerr).To(BeNil())
	Expect(item.Role).To(Equal(gatewayAccess.TierUser))
}

// A Grant that targets a user who is already an owner is a change, not a fresh
// grant; an admin must not be able to use it to demote or alter an owner (GTW-ACC-08).
func TestGrant_AdminCannotDemoteOwner(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-admin-nodemote-owner"
	seed(t, gw, "owner-dm", roles.RoleGatewayOwner)  // existing owner (target)
	seed(t, gw, "owner-dm2", roles.RoleGatewayOwner) // second owner, so last-owner guard is not the cause
	admin := seed(t, gw, "admin-dm", roles.RoleGatewayAdmin)

	dir := realm(gatewayAccess.DirectoryUser{Username: "owner-dm", Name: "Owner DM"})
	svc := accessSvc(dir)
	_, aerr := svc.Grant(context.Background(), gw, admin, gatewayAccess.GrantInput{Username: "owner-dm", Role: gatewayAccess.TierUser})
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))
}

// Verifies: GTW-ACC-05.01, GTW-ACC-05.04
func TestChangeRole_PromoteInPlaceKeepsBindingID(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-change-inplace"
	owner := seed(t, gw, "owner-ip", roles.RoleGatewayOwner)
	target := seed(t, gw, "target-ip", roles.RoleGatewayViewer)

	svc := accessSvc(realm(
		gatewayAccess.DirectoryUser{Username: "target-ip", Subject: "sub-target-ip"},
	))
	// Capture the original binding id.
	before, _, _, _, _ := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	var beforeID string
	for _, it := range before {
		if it.UserID == target {
			beforeID = it.RoleBindingID
		}
	}
	Expect(beforeID).NotTo(BeEmpty())

	item, aerr := svc.ChangeRole(context.Background(), gw, owner, target, gatewayAccess.ChangeRoleInput{Role: gatewayAccess.TierAdmin})
	Expect(aerr).To(BeNil())
	Expect(item.Role).To(Equal(gatewayAccess.TierAdmin))
	// In-place update (GTW-ACC-05): same binding id, no delete-then-create.
	Expect(item.RoleBindingID).To(Equal(beforeID))

	// Exactly one binding remains for the target (GTW-ACC-10).
	after, _, _, _, _ := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	count := 0
	for _, it := range after {
		if it.UserID == target {
			count++
		}
	}
	Expect(count).To(Equal(1))
}

// Verifies: GTW-ACC-05.03
func TestChangeRole_AdminCannotPromoteToOwner(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-admin-nopromote"
	seed(t, gw, "owner-ap2", roles.RoleGatewayOwner)
	admin := seed(t, gw, "admin-ap2", roles.RoleGatewayAdmin)
	target := seed(t, gw, "viewer-ap2", roles.RoleGatewayViewer)

	svc := accessSvc(realm())
	_, aerr := svc.ChangeRole(context.Background(), gw, admin, target, gatewayAccess.ChangeRoleInput{Role: gatewayAccess.TierOwner})
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))
}

// Verifies: GTW-ACC-07.01
func TestLastOwner_SoleOwnerCannotDemote(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-sole-demote"
	owner := seed(t, gw, "sole-owner-d", roles.RoleGatewayOwner)

	svc := accessSvc(realm())
	_, aerr := svc.ChangeRole(context.Background(), gw, owner, owner, gatewayAccess.ChangeRoleInput{Role: gatewayAccess.TierUser})
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusConflict))
	Expect(aerr.Message).NotTo(BeEmpty())
}

// Verifies: GTW-ACC-07.02
func TestLastOwner_SoleOwnerCannotBeRevoked(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-sole-revoke"
	owner := seed(t, gw, "sole-owner-r", roles.RoleGatewayOwner)

	svc := accessSvc(realm())
	aerr := svc.Revoke(context.Background(), gw, owner, owner)
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusConflict))
}

// Verifies: GTW-ACC-06.02
func TestRevoke_OwnerSelfWhenAnotherOwnerRemains(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-two-owners"
	a := seed(t, gw, "owner-a-two", roles.RoleGatewayOwner)
	seed(t, gw, "owner-e-two", roles.RoleGatewayOwner)

	svc := accessSvc(realm())
	aerr := svc.Revoke(context.Background(), gw, a, a)
	Expect(aerr).To(BeNil())

	tier, _ := userTierOf(svc, gw, a)
	Expect(tier).To(Equal(""))
}

// Verifies: GTW-ACC-06.03
func TestRevoke_AdminCannotRevokeOwner(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-admin-norevoke-owner"
	owner := seed(t, gw, "owner-nr", roles.RoleGatewayOwner)
	admin := seed(t, gw, "admin-nr", roles.RoleGatewayAdmin)

	svc := accessSvc(realm())
	aerr := svc.Revoke(context.Background(), gw, admin, owner)
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))
}

// Verifies: GTW-ACC-08.01, SEC-RBAC-06.05
func TestViewerCannotManage(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-viewer-nomanage"
	seed(t, gw, "owner-vn", roles.RoleGatewayOwner)
	viewer := seed(t, gw, "viewer-vn", roles.RoleGatewayViewer)

	dir := realm(gatewayAccess.DirectoryUser{Username: "newbie"})
	svc := accessSvc(dir)
	_, aerr := svc.Grant(context.Background(), gw, viewer, gatewayAccess.GrantInput{Username: "newbie", Role: gatewayAccess.TierUser})
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))
}

// Verifies: GTW-ACC-10.01
func TestIdempotentRegrant(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-idempotent"
	owner := seed(t, gw, "owner-id", roles.RoleGatewayOwner)
	dir := realm(gatewayAccess.DirectoryUser{Username: "repeat", Subject: "sub-repeat"})
	svc := accessSvc(dir)

	_, aerr := svc.Grant(context.Background(), gw, owner, gatewayAccess.GrantInput{Username: "repeat", Role: gatewayAccess.TierUser})
	Expect(aerr).To(BeNil())
	_, aerr = svc.Grant(context.Background(), gw, owner, gatewayAccess.GrantInput{Username: "repeat", Role: gatewayAccess.TierUser})
	Expect(aerr).To(BeNil())

	items, _, _, _, _ := svc.List(context.Background(), gw, owner, gatewayAccess.ListOptions{Page: 1, Size: 50})
	count := 0
	for _, it := range items {
		if it.Username == "repeat" {
			count++
		}
	}
	Expect(count).To(Equal(1))
}

// Verifies: GTW-ACC-09.01, GTW-ACC-09.02
func TestDirectorySearch_Authorization(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-dir-authz"
	admin := seed(t, gw, "admin-dir", roles.RoleGatewayAdmin)
	viewer := seed(t, gw, "viewer-dir", roles.RoleGatewayViewer)

	dir := realm(
		gatewayAccess.DirectoryUser{Username: "dana", Name: "Dana"},
		gatewayAccess.DirectoryUser{Username: "dale", Name: "Dale"},
	)
	svc := accessSvc(dir)

	// Viewer cannot search.
	_, aerr := svc.SearchDirectory(context.Background(), gw, viewer, "da")
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusForbidden))

	// Admin can.
	candidates, aerr := svc.SearchDirectory(context.Background(), gw, admin, "da")
	Expect(aerr).To(BeNil())
	Expect(len(candidates)).To(Equal(2))
}

// userTierOf lists access and returns the target's tier via capabilities-style
// lookup (the caller is the subject here).
func userTierOf(svc gatewayAccess.Service, gw, userID string) (string, error) {
	items, _, _, _, aerr := svc.List(context.Background(), gw, userID, gatewayAccess.ListOptions{Page: 1, Size: 100})
	if aerr != nil {
		return "", aerr
	}
	for _, it := range items {
		if it.UserID == userID {
			return it.Role, nil
		}
	}
	return "", nil
}

// seedPlatformAdmin provisions a user and gives them the global platform:admin
// binding (as JWT sync does in production), with NO gateway-scoped binding, so
// their access-management authority comes solely from platform:admin (GTW-ACC-08).
func seedPlatformAdmin(t *testing.T, username string) string {
	t.Helper()
	uid, err := userService().UpsertByUsername(context.Background(), strings.ToLower(username), nil, nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(rbService().SyncJWTRoles(context.Background(), uid, []string{roles.RolePlatformAdmin})).To(Succeed())
	return uid
}

// hasGatewayBinding reports whether userID holds any gateway-scoped binding on gw.
func hasGatewayBinding(t *testing.T, userID, gw string) bool {
	t.Helper()
	summaries, err := rbService().FindBindingsByUserID(context.Background(), userID)
	Expect(err).NotTo(HaveOccurred())
	for _, b := range summaries {
		if b.Scope == roleBindings.ScopeGateway && b.GatewayID != nil && *b.GatewayID == gw {
			return true
		}
	}
	return false
}

// GTW-ACC-08: a platform:admin manages access on any gateway with owner-equivalent
// authority (including assigning the owner tier) without holding a per-gateway
// binding, the reported capabilities reflect that, and doing so grants the
// platform admin no gateway login (no gateway-scoped binding is created for it).
// Verifies: GTW-ACC-08.03, GTW-ACC-08.04, SEC-RBAC-07.04
func TestPlatformAdmin_ManagesAccessWithoutBindingOrLogin(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()
	gw := "gw-padmin-manage"
	seed(t, gw, "owner-pa", roles.RoleGatewayOwner)
	padmin := seedPlatformAdmin(t, "padmin-pa")

	dir := realm(gatewayAccess.DirectoryUser{Username: "erin", Name: "Erin"})
	svc := accessSvc(dir)

	// Capabilities are owner-equivalent even though padmin has no binding on gw.
	_, _, _, caps, aerr := svc.List(context.Background(), gw, padmin, gatewayAccess.ListOptions{Page: 1, Size: 50})
	Expect(aerr).To(BeNil())
	Expect(caps.CallerRole).To(Equal(gatewayAccess.TierOwner))
	Expect(caps.CanManageAccess).To(BeTrue())
	Expect(caps.CanManageOwners).To(BeTrue())

	// Can assign the owner tier - an owner-only operation a gateway:admin cannot do.
	item, aerr := svc.Grant(context.Background(), gw, padmin, gatewayAccess.GrantInput{Username: "erin", Role: gatewayAccess.TierOwner})
	Expect(aerr).To(BeNil())
	Expect(item.Role).To(Equal(gatewayAccess.TierOwner))

	// Can search the directory (GTW-ACC-09).
	candidates, aerr := svc.SearchDirectory(context.Background(), gw, padmin, "er")
	Expect(aerr).To(BeNil())
	Expect(len(candidates)).To(Equal(1))

	// Login-safety: managing access created NO gateway-scoped binding for padmin,
	// so the platform admin has no openshell login on gw.
	Expect(hasGatewayBinding(t, padmin, gw)).To(BeFalse())
}

// GTW-ACC-07/GTW-ACC-08: a platform:admin may revoke an owner while another owner
// remains, but is still blocked from removing the last remaining owner.
// Verifies: GTW-ACC-08.05, GTW-ACC-07.02
func TestPlatformAdmin_RevokeOwnerGuardedByLastOwner(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	gw := "gw-padmin-revoke"
	owner1 := seed(t, gw, "owner-r1", roles.RoleGatewayOwner)
	owner2 := seed(t, gw, "owner-r2", roles.RoleGatewayOwner)
	padmin := seedPlatformAdmin(t, "padmin-rv")

	svc := accessSvc(realm())

	// Two owners exist: the platform admin may revoke one.
	aerr := svc.Revoke(context.Background(), gw, padmin, owner2)
	Expect(aerr).To(BeNil())

	// One owner remains: the platform admin may not remove the last owner (GTW-ACC-07).
	aerr = svc.Revoke(context.Background(), gw, padmin, owner1)
	Expect(aerr).NotTo(BeNil())
	Expect(aerr.Status).To(Equal(http.StatusConflict))
}

// seedWithProfile provisions a user with a stored email/name (unlike seed,
// which leaves both nil) and gives them roleName on gatewayID. Use this when
// a test needs a later request's claims to present a *changed* email/name so
// the conditional-write path -- not the already-covered no-op path -- is the
// one under test.
func seedWithProfile(t *testing.T, gatewayID, username, email, name, roleName string) string {
	t.Helper()
	uid, err := userService().UpsertByUsername(context.Background(), strings.ToLower(username), &email, &name)
	Expect(err).NotTo(HaveOccurred())
	_, serr := rbService().SetGatewayRole(context.Background(), uid, gatewayID, roleName)
	Expect(serr).To(BeNil())
	return uid
}

// grantInOwnRequestTransaction reproduces, at the function-call level, the
// exact per-request transaction shape TransactionMiddleware and
// UserProvisioningMiddleware give a real HTTP request: db.NewContext binds
// one transaction to ctx (as TransactionMiddleware does per request), the
// caller's own conditional profile write runs first in that ctx (as
// UserProvisioningMiddleware does before any handler runs), then Grant's
// target pre-provisioning and role bind run in the same ctx, and db.Resolve
// commits or rolls back (as TransactionMiddleware's deferred resolve does)
// when the call returns. This is what actually puts two row writes under one
// transaction's lock lifetime -- the precondition for the deadlock this test
// guards against -- without needing a real HTTP round trip, JWT, or the
// directory-resolver override (which only takes effect for a fresh
// ServiceFrom() call, not the handler bound once at router registration).
func grantInOwnRequestTransaction(svc gatewayAccess.Service, callerUsername, callerEmail, callerName, gatewayID, targetUsername string) *gatewayAccess.APIError {
	sessionFactory := environments.Environment().Database.SessionFactory
	ctx, err := db.NewContext(context.Background(), sessionFactory)
	Expect(err).NotTo(HaveOccurred())
	defer db.Resolve(ctx)

	callerID, uerr := userService().UpsertByUsername(ctx, callerUsername, &callerEmail, &callerName)
	Expect(uerr).NotTo(HaveOccurred())

	_, aerr := svc.Grant(ctx, gatewayID, callerID, gatewayAccess.GrantInput{Username: targetUsername, Role: gatewayAccess.TierUser})
	return aerr
}

// TestGrant_ConcurrentMutualGrantsWithChangedProfilesDoNotDeadlock guards the
// RBAC-3 "Mutual access grant does not deadlock" guarantee under the
// condition Amber's PR #638 review flagged as untested: two callers whose
// directory profile changed since the last request grant each other access
// at the same time. Each request's self-upsert (changed claims -> a real
// UPDATE) and its Grant's target pre-provisioning (also a real UPDATE, since
// the fake directory disagrees with what's stored) run inside the one
// transaction db.NewContext binds to that request -- the exact lock shape
// (own row, then the other's) that deadlocks if the two requests take it in
// opposite order. sqlUserDao serializes that conditional write through a
// single advisory lock (userProfileWriteLockType) instead of the row lock
// directly, so the two requests can only ever queue behind one shared
// resource, never each hold a different one while waiting on the other's.
// Verifies: SEC-RBAC-03.05
func TestGrant_ConcurrentMutualGrantsWithChangedProfilesDoNotDeadlock(t *testing.T) {
	test.RegisterIntegration(t)
	defer gatewayAccess.SetDirectoryResolver(nil)
	defer withDefaultWorkspaceBootstrap()()

	gwAlice := "gw-mutual-alice"
	gwBob := "gw-mutual-bob"

	// Each user already has a stored profile that differs from what their
	// next request's claims -- and the directory -- will present.
	seedWithProfile(t, gwAlice, "mutual-alice", "alice-old@example.com", "Alice Old", roles.RoleGatewayOwner)
	seedWithProfile(t, gwBob, "mutual-bob", "bob-old@example.com", "Bob Old", roles.RoleGatewayOwner)

	dir := realm(
		gatewayAccess.DirectoryUser{Username: "mutual-alice", Name: "Alice New", Email: "alice-new@example.com"},
		gatewayAccess.DirectoryUser{Username: "mutual-bob", Name: "Bob New", Email: "bob-new@example.com"},
	)
	svc := accessSvc(dir)

	var aliceErr, bobErr *gatewayAccess.APIError
	done := make(chan struct{}, 2)

	go func() {
		defer func() { done <- struct{}{} }()
		aliceErr = grantInOwnRequestTransaction(svc, "mutual-alice", "alice-new@example.com", "Alice New", gwAlice, "mutual-bob")
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		bobErr = grantInOwnRequestTransaction(svc, "mutual-bob", "bob-new@example.com", "Bob New", gwBob, "mutual-alice")
	}()
	<-done
	<-done

	Expect(aliceErr).To(BeNil())
	Expect(bobErr).To(BeNil())

	// Both self- and target-upserts actually wrote the changed claims, so
	// this proved the write path, not the already-covered no-op path.
	alice, aerr := userService().GetByUsername(context.Background(), "mutual-alice")
	Expect(aerr).NotTo(HaveOccurred())
	Expect(alice.Name).NotTo(BeNil())
	Expect(*alice.Name).To(Equal("Alice New"))
	bob, berr := userService().GetByUsername(context.Background(), "mutual-bob")
	Expect(berr).NotTo(HaveOccurred())
	Expect(bob.Name).NotTo(BeNil())
	Expect(*bob.Name).To(Equal("Bob New"))
}
