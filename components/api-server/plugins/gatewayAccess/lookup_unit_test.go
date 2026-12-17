package gatewayAccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// perUserBindings returns the gateway-scoped bindings of each user, so the
// caller's tier and the account's tier are read separately.
type perUserBindings struct {
	roleByUser map[string]string
	platform   map[string]string
}

func (p perUserBindings) FindBindingsByUserID(_ context.Context, userID string) ([]rbac.BindingSummary, error) {
	out := []rbac.BindingSummary{}
	if role := p.roleByUser[userID]; role != "" {
		out = append(out, rbac.BindingSummary{RoleName: role, Scope: roleBindings.ScopeGateway, GatewayID: strPtr("gw-1")})
	}
	if role := p.platform[userID]; role != "" {
		out = append(out, rbac.BindingSummary{RoleName: role, Scope: "platform"})
	}
	return out, nil
}

func (perUserBindings) SetGatewayRole(context.Context, string, string, string) (*roleBindings.RoleBinding, *trexerrors.ServiceError) {
	return nil, nil
}

func (perUserBindings) RevokeGatewayAccess(context.Context, string, string) (int, *trexerrors.ServiceError) {
	return 0, nil
}

func newLookupService() (Service, *fakeAccessDao) {
	accountUser := "account-user"
	disabledUser := "disabled-user"
	dao := &fakeAccessDao{serviceAccounts: map[string]serviceAccountRow{
		"hs-psa-fleet":    {ID: "fleet", Name: "fleet-bot", Status: "ready", UserID: &accountUser},
		"hs-psa-disabled": {ID: "disabled", Name: "old-bot", Status: "disabled", UserID: &disabledUser},
		"hs-psa-pending":  {ID: "pending", Name: "new-bot", Status: "provisioning"},
	}}
	bindings := perUserBindings{
		roleByUser: map[string]string{
			"owner": roles.RoleGatewayOwner, "admin": roles.RoleGatewayAdmin, "viewer": roles.RoleGatewayViewer,
			disabledUser: roles.RoleGatewayAdmin,
		},
		platform: map[string]string{"platform-admin": roles.RolePlatformAdmin},
	}
	return NewService(dao, bindings, &fakeUserDirectory{}, nil, db.NewNoOpLockFactory(), nil, nil), dao
}

// Verifies: GTW-ACC-16.01, GTW-ACC-16.02, GTW-ACC-16.03
func TestLookupServiceAccountReturnsStateAndAccess(t *testing.T) {
	service, _ := newLookupService()
	ctx := context.Background()

	found, problem := service.LookupServiceAccount(ctx, "gw-1", "owner", "hs-psa-fleet")
	if problem != nil {
		t.Fatalf("LookupServiceAccount() problem = %#v", problem)
	}
	if found != (ServiceAccountLookup{ID: "fleet", Name: "fleet-bot", Status: "ready"}) {
		t.Fatalf("LookupServiceAccount() = %#v, want the ready account without access", found)
	}

	disabled, problem := service.LookupServiceAccount(ctx, "gw-1", "admin", "hs-psa-disabled")
	if problem != nil {
		t.Fatalf("LookupServiceAccount() problem = %#v", problem)
	}
	if disabled != (ServiceAccountLookup{ID: "disabled", Name: "old-bot", Status: "disabled", HasAccess: true, Role: TierAdmin}) {
		t.Fatalf("LookupServiceAccount() = %#v, want the disabled account with admin access", disabled)
	}

	pending, problem := service.LookupServiceAccount(ctx, "gw-1", "platform-admin", "hs-psa-pending")
	if problem != nil {
		t.Fatalf("LookupServiceAccount() problem = %#v", problem)
	}
	if pending.HasAccess || pending.Role != "" || pending.Status != "provisioning" {
		t.Fatalf("LookupServiceAccount() = %#v, want a provisioning account without access", pending)
	}
}

// Verifies: GTW-ACC-16.04, GTW-ACC-16.05
func TestLookupServiceAccountMatchesOnlyTheExactClientID(t *testing.T) {
	service, _ := newLookupService()
	for _, clientID := range []string{"hs-psa-unknown", "fleet-bot", "hs-psa-fle", "HS-PSA-FLEET", " hs-psa-fleet"} {
		_, problem := service.LookupServiceAccount(context.Background(), "gw-1", "owner", clientID)
		if problem == nil || problem.Status != http.StatusNotFound {
			t.Fatalf("LookupServiceAccount(%q) problem = %#v, want 404", clientID, problem)
		}
	}
}

// Verifies: GTW-ACC-16.06
func TestLookupServiceAccountChecksAuthorizationFirst(t *testing.T) {
	service, dao := newLookupService()
	for _, clientID := range []string{"hs-psa-fleet", ""} {
		_, problem := service.LookupServiceAccount(context.Background(), "gw-1", "viewer", clientID)
		if problem == nil || problem.Status != http.StatusForbidden {
			t.Fatalf("viewer LookupServiceAccount(%q) problem = %#v, want 403", clientID, problem)
		}
	}
	if dao.lookups != 0 {
		t.Fatalf("a refused caller looked up %d accounts, want 0", dao.lookups)
	}
	_, problem := service.LookupServiceAccount(context.Background(), "gw-1", "owner", "  ")
	if problem == nil || problem.Status != http.StatusBadRequest {
		t.Fatalf("empty client_id problem = %#v, want 400", problem)
	}
}

func TestLookupServiceAccountResponseCarriesOnlyTheListedFields(t *testing.T) {
	recorder := httptest.NewRecorder()
	writeJSON(recorder, http.StatusOK, presentServiceAccountLookup(ServiceAccountLookup{ID: "fleet", Name: "fleet-bot", Status: "ready"}))
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := map[string]any{"id": "fleet", "name": "fleet-bot", "status": "ready", "has_access": false}
	if len(body) != len(want) {
		t.Fatalf("response = %v, want exactly %v", body, want)
	}
	for key, value := range want {
		if body[key] != value {
			t.Fatalf("response[%q] = %v, want %v", key, body[key], value)
		}
	}
}

// Verifies: GTW-ACC-03.08
func TestParseListOptionsValidatesType(t *testing.T) {
	for value, want := range map[string]string{"": "", "user": TypeUser, "service_account": TypeServiceAccount} {
		options, problem := parseListOptions(httptest.NewRequest(http.MethodGet, "/access?type="+value, nil))
		if problem != nil || options.Type != want {
			t.Fatalf("parseListOptions(type=%q) = %#v, %#v", value, options, problem)
		}
	}
	_, problem := parseListOptions(httptest.NewRequest(http.MethodGet, "/access?type=robot", nil))
	if problem == nil || problem.Status != http.StatusBadRequest {
		t.Fatalf("parseListOptions(type=robot) problem = %#v, want 400", problem)
	}
}
