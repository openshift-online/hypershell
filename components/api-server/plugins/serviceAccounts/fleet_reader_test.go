package serviceAccounts

import (
	"net/http"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

func fleetReaderBinding() rbac.BindingSummary {
	return rbac.BindingSummary{RoleName: roleFleetReader, Scope: "global"}
}

func seedTwoCreators(dao *memoryDAO, now time.Time) {
	dao.seed(
		&OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "bot-a", CreatedByUserID: "creator-a", Status: StatusReady, Role: RoleUser, CredentialType: CredentialTypeClientSecret, Subject: "sub-a", ExpiresAt: now.Add(time.Hour)},
		&OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "bot-b", CreatedByUserID: "creator-b", Status: StatusReady, Role: RoleAdmin, CredentialType: CredentialTypeClientSecret, Subject: "sub-b", ExpiresAt: now.Add(time.Hour)},
	)
}

// TestFleetReaderListsEveryAccountWithoutCapabilities covers SEC-RBAC-29.08: a
// caller holding only fleet:reader lists every OpenShellGatewayServiceAccount on
// a gateway it has no binding on, and the capabilities report nothing.
func TestFleetReaderListsEveryAccountWithoutCapabilities(t *testing.T) {
	now := time.Now().UTC()
	dao := newMemoryDAO()
	seedTwoCreators(dao, now)
	bindings := fakeBindings{byUser: map[string][]rbac.BindingSummary{"prober": {fleetReaderBinding()}}}
	svc := newTestService(dao, &fakeKeycloak{configured: true}, bindings, now)

	items, total, access, _, problem := svc.List(t.Context(), "gateway-id", "prober", ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "asc"})
	if problem != nil {
		t.Fatalf("List() problem = %#v, want the fleet reader to list the accounts", problem)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total = %d, items = %d, want both accounts", total, len(items))
	}
	caps := presentCapabilities(access)
	if caps.CanCreate || caps.CanManageAll || len(caps.AllowedRoles) != 0 || caps.AllowedRoles == nil {
		t.Fatalf("capabilities = %#v, want can_create false, allowed_roles [], can_manage_all false", caps)
	}
}

// TestFleetReaderGetsNoOtherServiceAccountOperation covers the service side of
// SEC-RBAC-29.09: fleet:reader without a binding cannot read one account,
// change its role, revoke, delete, or create one; each is 404, as for any
// caller with no gateway binding.
func TestFleetReaderGetsNoOtherServiceAccountOperation(t *testing.T) {
	now := time.Now().UTC()
	dao := newMemoryDAO()
	seedTwoCreators(dao, now)
	bindings := fakeBindings{byUser: map[string][]rbac.BindingSummary{"prober": {fleetReaderBinding()}}}
	svc := newTestService(dao, &fakeKeycloak{configured: true}, bindings, now)

	items, _, _, _, problem := svc.List(t.Context(), "gateway-id", "prober", ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "asc"})
	if problem != nil || len(items) == 0 {
		t.Fatalf("List() = %d items, problem %#v", len(items), problem)
	}
	id := items[0].ID

	if _, _, problem := svc.Get(t.Context(), "gateway-id", id, "prober"); problem == nil || problem.Status != http.StatusNotFound {
		t.Errorf("Get() problem = %#v, want 404", problem)
	}
	if _, _, problem := svc.UpdateRole(t.Context(), "gateway-id", id, "prober", RoleUpdateInput{Role: RoleUser}); problem == nil || problem.Status != http.StatusNotFound {
		t.Errorf("UpdateRole() problem = %#v, want 404", problem)
	}
	if _, _, problem := svc.Revoke(t.Context(), "gateway-id", id, "prober"); problem == nil || problem.Status != http.StatusNotFound {
		t.Errorf("Revoke() problem = %#v, want 404", problem)
	}
	if _, _, problem := svc.Delete(t.Context(), "gateway-id", id, "prober"); problem == nil || problem.Status != http.StatusNotFound {
		t.Errorf("Delete() problem = %#v, want 404", problem)
	}
	if result, problem := svc.Create(t.Context(), "gateway-id", "prober", CreateInput{Name: "x", Role: RoleUser}); problem == nil || result != nil {
		t.Errorf("Create() = %#v, %#v, want a refusal and no client secret", result, problem)
	}
}

// TestFleetReaderWithViewerBindingListsAllCapabilitiesFollowBinding covers the
// OSG-SACC rule: fleet:reader plus a gateway:viewer binding lists every account,
// and the capabilities follow the viewer binding.
func TestFleetReaderWithViewerBindingListsAllCapabilitiesFollowBinding(t *testing.T) {
	now := time.Now().UTC()
	dao := newMemoryDAO()
	seedTwoCreators(dao, now)
	both := append(binding("gateway:viewer"), fleetReaderBinding())
	bindings := fakeBindings{byUser: map[string][]rbac.BindingSummary{"creator-a": both}}
	svc := newTestService(dao, &fakeKeycloak{configured: true}, bindings, now)

	items, total, access, _, problem := svc.List(t.Context(), "gateway-id", "creator-a", ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "asc"})
	if problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total = %d, items = %d, want every account", total, len(items))
	}
	caps := presentCapabilities(access)
	if !caps.CanCreate || caps.CanManageAll || len(caps.AllowedRoles) != 1 || caps.AllowedRoles[0] != RoleUser {
		t.Fatalf("capabilities = %#v, want the viewer capabilities", caps)
	}
}

// TestViewerWithoutFleetReaderStillListsOwnAccounts guards the existing rule: a
// gateway:viewer without fleet:reader lists only the accounts it created.
func TestViewerWithoutFleetReaderStillListsOwnAccounts(t *testing.T) {
	now := time.Now().UTC()
	dao := newMemoryDAO()
	seedTwoCreators(dao, now)
	svc := newTestService(dao, &fakeKeycloak{configured: true}, testBindings("creator-a", "gateway:viewer"), now)

	items, _, _, _, problem := svc.List(t.Context(), "gateway-id", "creator-a", ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "asc"})
	if problem != nil || len(items) != 1 || items[0].CreatedByUserID != "creator-a" {
		t.Fatalf("List() = %#v, problem %#v, want only the viewer's own account", items, problem)
	}
}
