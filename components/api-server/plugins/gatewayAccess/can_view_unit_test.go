package gatewayAccess

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
)

// Verifies: GTW-ACC-03.09
func TestListComputesRowsForTheCaller(t *testing.T) {
	deps := newBootstrapTestDeps()
	if _, _, _, _, problem := deps.service.List(context.Background(), "gateway-id", "owner", ListOptions{}); problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	if want := (accessViewer{userID: "owner"}); deps.dao.listViewer != want {
		t.Fatalf("list viewer = %#v, want %#v", deps.dao.listViewer, want)
	}

	deps.bindings.byUserGateway["padmin:platform"] = roles.RolePlatformAdmin
	if _, _, _, _, problem := deps.service.List(context.Background(), "gateway-id", "padmin", ListOptions{}); problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	if want := (accessViewer{userID: "padmin", platformAdmin: true}); deps.dao.listViewer != want {
		t.Fatalf("list viewer = %#v, want %#v", deps.dao.listViewer, want)
	}
}

// Verifies: GTW-ACC-03.09
func TestGrantResponseIsComputedForTheCaller(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.dao.roleName = tierToRoleName(TierAdmin)
	if _, problem := deps.service.Grant(context.Background(), "gateway-id", "owner", GrantInput{Username: "target", Role: TierAdmin}); problem != nil {
		t.Fatalf("Grant() problem = %#v", problem)
	}
	if want := (accessViewer{userID: "owner"}); deps.dao.getViewer != want {
		t.Fatalf("grant viewer = %#v, want %#v", deps.dao.getViewer, want)
	}
}

// Verifies: GTW-ACC-03.09
func TestGrantItemCarriesCanViewServiceAccountOnlyForAccounts(t *testing.T) {
	accountID, clientID := "psa-1", "hs-psa-psa-1"
	for _, test := range []struct {
		name string
		row  accessRow
		want map[string]any
	}{
		{name: "person", row: accessRow{UserID: "u1", Username: "dana", RoleName: roles.RoleGatewayViewer}, want: map[string]any{}},
		{name: "viewable account", row: accessRow{UserID: "u2", Username: "service-account-hs-psa-psa-1", RoleName: roles.RoleGatewayAdmin, ServiceAccountID: &accountID, ClientID: &clientID, CanViewServiceAccount: boolPtr(true)}, want: map[string]any{"can_view_service_account": true}},
		{name: "other account", row: accessRow{UserID: "u3", Username: "service-account-hs-psa-psa-1", RoleName: roles.RoleGatewayAdmin, ServiceAccountID: &accountID, ClientID: &clientID, CanViewServiceAccount: boolPtr(false)}, want: map[string]any{"can_view_service_account": false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(presentGrant(grantItemFromRow(test.row)))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			decoded := map[string]any{}
			if err := json.Unmarshal(body, &decoded); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got, present := decoded["can_view_service_account"]
			want, wantPresent := test.want["can_view_service_account"]
			if present != wantPresent || got != want {
				t.Fatalf("can_view_service_account = %v (present %v), want %v (present %v); body %s", got, present, want, wantPresent, body)
			}
		})
	}
}

func boolPtr(value bool) *bool { return &value }

// Verifies: GTW-ACC-03.10, GTW-ACC-03.11, GTW-ACC-08.06
// A caller holding only fleet:reader lists access as a plain viewer (not a
// platform admin), so every PlatformServiceAccount row it does not own reports
// can_view_service_account false; it gets no management capability, and every
// management operation returns 403.
func TestFleetReaderListsWithoutManagementOrAccountViews(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bindings.globalByUser = map[string]string{"freader": roles.RoleFleetReader}

	_, _, _, caps, problem := deps.service.List(context.Background(), "gateway-id", "freader", ListOptions{})
	if problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	if want := (accessViewer{userID: "freader"}); deps.dao.listViewer != want {
		t.Fatalf("list viewer = %#v, want %#v (no platform-admin view of accounts)", deps.dao.listViewer, want)
	}
	if caps.CanManageAccess || caps.CanManageOwners {
		t.Fatalf("capabilities = %#v, want no management capability", caps)
	}

	ctx := context.Background()
	// The role change and revoke target the gateway's existing owner, so the
	// refusal comes from authorization, not from a missing target.
	if _, problem := deps.service.Grant(ctx, "gateway-id", "freader", GrantInput{Username: "target", Role: TierUser}); problem == nil || problem.Status != 403 {
		t.Errorf("Grant() problem = %#v, want 403", problem)
	}
	if _, problem := deps.service.ChangeRole(ctx, "gateway-id", "freader", "owner", TierUser); problem == nil || problem.Status != 403 {
		t.Errorf("ChangeRole() problem = %#v, want 403", problem)
	}
	if problem := deps.service.Revoke(ctx, "gateway-id", "freader", "owner"); problem == nil || problem.Status != 403 {
		t.Errorf("Revoke() problem = %#v, want 403", problem)
	}
	if _, problem := deps.service.SearchDirectory(ctx, "gateway-id", "freader", "ali"); problem == nil || problem.Status != 403 {
		t.Errorf("SearchDirectory() problem = %#v, want 403", problem)
	}
	if _, problem := deps.service.LookupServiceAccount(ctx, "gateway-id", "freader", "hs-psa-x"); problem == nil || problem.Status != 403 {
		t.Errorf("LookupServiceAccount() problem = %#v, want 403", problem)
	}
}

// Verifies: GTW-ACC-03.12, OBS-PRB-13.08
// A fleet:reader caller has no binding on the gateway, so the access list reads
// the gateway: a missing gateway is 404, not an empty list, and the journey
// probe can confirm the canary is gone.
func TestFleetReaderListOfMissingGatewayIsNotFound(t *testing.T) {
	deps := newBootstrapTestDeps()
	deps.bindings.globalByUser = map[string]string{"freader": roles.RoleFleetReader}
	deps.service.(*service).gateways = missingGatewayLookup{}

	_, _, _, _, problem := deps.service.List(context.Background(), "gateway-id", "freader", ListOptions{})
	if problem == nil || problem.Status != http.StatusNotFound {
		t.Fatalf("List() problem = %#v, want 404", problem)
	}
}
