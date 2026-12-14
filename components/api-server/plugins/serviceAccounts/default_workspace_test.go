package serviceAccounts

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// memoryMembership is the in-memory form of one
// service_account_default_workspace_memberships row.
type memoryMembership struct {
	id            string
	accountID     string
	gatewayID     string
	status        string
	reason        string
	message       string
	attempts      int
	nextAttemptAt time.Time
	retryAfter    time.Duration
	leaseToken    string
	correlationID string
}

func (d *memoryDAO) enqueueDefaultWorkspace(_ context.Context, accountID, gatewayID, correlationID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.enqueueErr != nil {
		d.aborted = true
		return d.enqueueErr
	}
	if d.memberships == nil {
		d.memberships = map[string]*memoryMembership{}
	}
	d.memberships[accountID] = &memoryMembership{
		id: "membership-" + accountID, accountID: accountID, gatewayID: gatewayID,
		status: defaultWorkspaceBootstrap.MembershipPending, nextAttemptAt: time.Now(), correlationID: correlationID,
	}
	return nil
}

func (d *memoryDAO) defaultWorkspaceStates(_ context.Context, accountIDs []string) (map[string]defaultWorkspaceBootstrap.MembershipState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.statesErr != nil {
		return nil, d.statesErr
	}
	states := map[string]defaultWorkspaceBootstrap.MembershipState{}
	for _, id := range accountIDs {
		if row, ok := d.memberships[id]; ok {
			states[id] = membershipState(defaultWorkspaceRow{
				ServiceAccountID: id, Status: row.status, ReasonCode: &row.reason, ReasonMessage: &row.message,
			})
		}
	}
	return states, nil
}

func (d *memoryDAO) claimDefaultWorkspaces(_ context.Context, limit int, lease time.Duration, token string) ([]defaultWorkspaceClaim, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	claims := []defaultWorkspaceClaim{}
	for _, row := range d.memberships {
		if len(claims) == limit {
			break
		}
		if row.status == defaultWorkspaceBootstrap.MembershipReady || row.nextAttemptAt.After(now) {
			continue
		}
		row.leaseToken = token
		row.nextAttemptAt = now.Add(lease)
		claims = append(claims, defaultWorkspaceClaim{
			ID: row.id, ServiceAccountID: row.accountID, GatewayID: row.gatewayID,
			Attempts: row.attempts, CorrelationID: row.correlationID,
		})
	}
	return claims, nil
}

func (d *memoryDAO) finishDefaultWorkspace(_ context.Context, id, token string, outcome defaultWorkspaceOutcome) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.membershipByID(id)
	if row == nil || row.leaseToken != token {
		return nil
	}
	row.attempts++
	row.leaseToken = ""
	if outcome.ready {
		row.status, row.reason, row.message = defaultWorkspaceBootstrap.MembershipReady, "", ""
		return nil
	}
	row.status, row.reason, row.message = defaultWorkspaceBootstrap.MembershipFailed, outcome.reason, outcome.message
	row.retryAfter = outcome.retryAfter
	row.nextAttemptAt = time.Now().Add(outcome.retryAfter)
	return nil
}

func (d *memoryDAO) dropDefaultWorkspace(_ context.Context, id, token string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if row := d.membershipByID(id); row != nil && row.leaseToken == token {
		delete(d.memberships, row.accountID)
	}
	return nil
}

// membershipByID returns the row with id. The caller holds d.mu.
func (d *memoryDAO) membershipByID(id string) *memoryMembership {
	for _, row := range d.memberships {
		if row.id == id {
			return row
		}
	}
	return nil
}

// membership returns a copy of the row of accountID, or nil.
func (d *memoryDAO) membership(accountID string) *memoryMembership {
	d.mu.Lock()
	defer d.mu.Unlock()
	row, ok := d.memberships[accountID]
	if !ok {
		return nil
	}
	copy := *row
	return &copy
}

// makeMembershipDue moves the next attempt of accountID to now, as if its
// backoff had passed.
func (d *memoryDAO) makeMembershipDue(accountID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if row, ok := d.memberships[accountID]; ok {
		row.nextAttemptAt = time.Now().Add(-time.Second)
	}
}

func newDefaultWorkspaceTestService(dao *memoryDAO, kc *fakeKeycloak, bootstrap defaultWorkspaceBootstrap.Service, gateway GatewayLookup) *service {
	svc := NewService(dao, gateway, testBindings("creator", "gateway:owner"), kc, bootstrap, db.NewNoOpLockFactory()).(*service)
	svc.now = func() time.Time { return time.Now().UTC() }
	return svc
}

// Verifies: GTW-BOOT-04.01, GTW-BOOT-04.02, GTW-BOOT-04.05
func TestCreateRecordsPendingDefaultWorkspaceForOpenShellUsersOnly(t *testing.T) {
	for _, test := range []struct {
		name string
		role string
		want bool
	}{
		{name: "user", role: RoleUser, want: true},
		{name: "admin", role: RoleAdmin, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			dao := newMemoryDAO()
			bootstrap := &fakeDefaultWorkspaceBootstrap{}
			svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, bootstrap, fakeGateway{gateway: testGateway()})

			result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot-" + test.name, Role: test.role})
			if problem != nil {
				t.Fatalf("Create() problem = %#v", problem)
			}
			if bootstrap.input != (defaultWorkspaceBootstrap.Input{}) {
				t.Fatalf("Create() called AddMember with %#v; the worker makes the call", bootstrap.input)
			}
			if result.Account.Status != StatusReady || result.Credential.ClientSecret == "" {
				t.Fatalf("account = %#v, want a ready account with its one-time credential", result.Account)
			}
			if !test.want {
				if result.Account.DefaultWorkspace != nil || dao.membership(result.Account.ID) != nil {
					t.Fatalf("default workspace = %#v, want no tracked membership", result.Account.DefaultWorkspace)
				}
				if claimed, err := svc.reconcileDefaultWorkspaces(t.Context()); err != nil || claimed != 0 {
					t.Fatalf("worker pass = %d, %v; want nothing to do", claimed, err)
				}
				return
			}
			if result.Account.DefaultWorkspace == nil || result.Account.DefaultWorkspace.Status != defaultWorkspaceBootstrap.MembershipPending {
				t.Fatalf("default workspace = %#v, want pending", result.Account.DefaultWorkspace)
			}

			claimed, err := svc.reconcileDefaultWorkspaces(t.Context())
			if err != nil || claimed != 1 {
				t.Fatalf("worker pass = %d, %v; want one attempt", claimed, err)
			}
			input := bootstrap.input
			if input.GatewayID != "gateway-id" || input.GatewayNamespace != testGateway().Namespace ||
				input.GatewayEndpoint != "https://gateway.example:443" || input.GatewayClusterID != "aws-spoke" ||
				input.Issuer != "https://issuer.example/realms/hypershell" || input.GatewayClientID != "gateway-client" ||
				input.Subject != "subject-id" || input.SubjectType != defaultWorkspaceBootstrap.SubjectTypeServiceAccount ||
				input.Role != "user" {
				t.Fatalf("AddMember input = %#v", input)
			}
			got, _, problem := svc.Get(t.Context(), "gateway-id", result.Account.ID, "creator")
			if problem != nil {
				t.Fatalf("Get() problem = %#v", problem)
			}
			if got.DefaultWorkspace == nil || got.DefaultWorkspace.Status != defaultWorkspaceBootstrap.MembershipReady {
				t.Fatalf("default workspace after the attempt = %#v, want ready", got.DefaultWorkspace)
			}
		})
	}
}

// Verifies: GTW-BOOT-04.03, GTW-BOOT-04.07, GTW-BOOT-10.02
func TestDefaultWorkspaceFailureKeepsTheAccountAndRetries(t *testing.T) {
	dao := newMemoryDAO()
	kc := &fakeKeycloak{configured: true}
	bootstrap := &fakeDefaultWorkspaceBootstrap{problem: &defaultWorkspaceBootstrap.APIError{
		Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: "HyperShell could not reach the gateway.",
	}}
	svc := newDefaultWorkspaceTestService(dao, kc, bootstrap, fakeGateway{gateway: testGateway()})

	result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser})
	if problem != nil {
		t.Fatalf("Create() problem = %#v, want success while the default workspace is pending", problem)
	}
	if _, err := svc.reconcileDefaultWorkspaces(t.Context()); err != nil {
		t.Fatalf("worker pass: %v", err)
	}
	if kc.deleteManagedCalls != 0 || len(kc.deletedUUIDs) != 0 {
		t.Fatalf("Keycloak deletes = %d managed, %v by UUID; the account must stay", kc.deleteManagedCalls, kc.deletedUUIDs)
	}
	items, _, _, _, problem := svc.List(t.Context(), "gateway-id", "creator", ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "asc"})
	if problem != nil || len(items) != 1 {
		t.Fatalf("List() = %#v, %#v", items, problem)
	}
	state := items[0].DefaultWorkspace
	if items[0].Status != StatusReady || state == nil || state.Status != defaultWorkspaceBootstrap.MembershipFailed ||
		state.Reason != "default_workspace_bootstrap_failed" || state.Message != "HyperShell could not reach the gateway." {
		t.Fatalf("account = %#v, default workspace = %#v, want a ready account with a failed membership and its reason", items[0], state)
	}
	row := dao.membership(result.Account.ID)
	if row.attempts != 1 || row.retryAfter != defaultWorkspaceBootstrap.FirstRetry {
		t.Fatalf("membership = %#v, want one attempt and the first backoff", row)
	}
	if claimed, _ := svc.reconcileDefaultWorkspaces(t.Context()); claimed != 0 {
		t.Fatalf("worker claimed %d rows before the backoff passed", claimed)
	}

	bootstrap.problem = nil
	dao.makeMembershipDue(result.Account.ID)
	if claimed, err := svc.reconcileDefaultWorkspaces(t.Context()); err != nil || claimed != 1 {
		t.Fatalf("retry pass = %d, %v", claimed, err)
	}
	got, _, problem := svc.Get(t.Context(), "gateway-id", result.Account.ID, "creator")
	if problem != nil || got.DefaultWorkspace == nil || got.DefaultWorkspace.Status != defaultWorkspaceBootstrap.MembershipReady ||
		got.DefaultWorkspace.Reason != "" || got.DefaultWorkspace.Message != "" {
		t.Fatalf("Get() = %#v, %#v; want ready without a reason after the retry", got, problem)
	}
}

func TestDefaultWorkspaceRetryBackoffDoublesToItsCap(t *testing.T) {
	for attempts, want := range map[int]time.Duration{
		1: 2 * time.Second, 2: 4 * time.Second, 3: 8 * time.Second, 8: 256 * time.Second, 9: 5 * time.Minute, 50: 5 * time.Minute,
	} {
		if got := defaultWorkspaceBootstrap.RetryAfter(attempts); got != want {
			t.Fatalf("RetryAfter(%d) = %s, want %s", attempts, got, want)
		}
	}
}

// Verifies: GTW-BOOT-04.04
func TestCreateCanSkipDefaultWorkspaceBootstrap(t *testing.T) {
	dao := newMemoryDAO()
	bootstrap := &fakeDefaultWorkspaceBootstrap{}
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, bootstrap, fakeGateway{gateway: testGateway()})

	result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{
		Name: "bot", Role: RoleUser, SkipDefaultWorkspaceBootstrap: true,
	})
	if problem != nil {
		t.Fatalf("Create() problem = %#v", problem)
	}
	if result.Account.Status != StatusReady || result.Account.DefaultWorkspace != nil || dao.membership(result.Account.ID) != nil {
		t.Fatalf("account = %#v, want a ready account with no tracked membership", result.Account)
	}
	if claimed, _ := svc.reconcileDefaultWorkspaces(t.Context()); claimed != 0 || bootstrap.input != (defaultWorkspaceBootstrap.Input{}) {
		t.Fatalf("worker claimed %d rows and called AddMember with %#v, want no call", claimed, bootstrap.input)
	}
}

// Verifies: GTW-BOOT-01.04
func TestCreateSkipsDefaultWorkspaceBootstrapForLegacyGateway(t *testing.T) {
	dao := newMemoryDAO()
	gateway := testGateway()
	gateway.ProvisioningConditions = nil
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: gateway})

	result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser})
	if problem != nil {
		t.Fatalf("Create() problem = %#v", problem)
	}
	if result.Account.Status != StatusReady || result.Account.DefaultWorkspace != nil || dao.membership(result.Account.ID) != nil {
		t.Fatalf("account = %#v, want a ready account with no tracked membership", result.Account)
	}
}

func TestCreateCleansUpWhenTheMembershipCannotBeRecorded(t *testing.T) {
	dao := newMemoryDAO()
	dao.enqueueErr = errors.New("database unavailable")
	kc := &fakeKeycloak{configured: true}
	svc := newDefaultWorkspaceTestService(dao, kc, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: testGateway()})

	result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser})
	if result != nil || problem == nil || problem.Status != http.StatusInternalServerError || problem.Code != "internal_error" {
		t.Fatalf("Create() = %#v, %#v; want an internal error", result, problem)
	}
	// The failed insert aborted the request transaction, so the 500 rolls
	// back the account row; the Keycloak client must still be deleted.
	if len(kc.deletedUUIDs) != 1 {
		t.Fatalf("Keycloak deletes = %v; want the provisioned client deleted", kc.deletedUUIDs)
	}
	if len(dao.memberships) != 0 {
		t.Fatalf("memberships = %#v; want none recorded", dao.memberships)
	}
}

// Verifies: GTW-BOOT-04.06
func TestDefaultWorkspaceWorkerDropsAMembershipThatIsNoLongerNeeded(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(*memoryDAO, string)
		gateway GatewayLookup
	}{
		{name: "revoked", change: func(dao *memoryDAO, id string) { dao.items[id].Status = StatusRevoked }},
		{name: "expired", change: func(dao *memoryDAO, id string) { dao.items[id].ExpiresAt = time.Now().Add(-time.Minute) }},
		{name: "deleted", change: func(dao *memoryDAO, id string) { delete(dao.items, id) }},
		{name: "role changed to admin", change: func(dao *memoryDAO, id string) { dao.items[id].Role = RoleAdmin }},
		{name: "gateway deleted", gateway: fakeGateway{serviceErr: trexerrors.NotFound("gateway not found")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dao := newMemoryDAO()
			bootstrap := &fakeDefaultWorkspaceBootstrap{}
			svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, bootstrap, fakeGateway{gateway: testGateway()})
			result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser})
			if problem != nil {
				t.Fatalf("Create() problem = %#v", problem)
			}
			if test.change != nil {
				dao.mu.Lock()
				test.change(dao, result.Account.ID)
				dao.mu.Unlock()
			}
			if test.gateway != nil {
				svc.gateways = test.gateway
			}
			if claimed, err := svc.reconcileDefaultWorkspaces(t.Context()); err != nil || claimed != 1 {
				t.Fatalf("worker pass = %d, %v", claimed, err)
			}
			if bootstrap.input != (defaultWorkspaceBootstrap.Input{}) {
				t.Fatalf("AddMember input = %#v, want no call", bootstrap.input)
			}
			if row := dao.membership(result.Account.ID); row != nil {
				t.Fatalf("membership = %#v, want it dropped", row)
			}
		})
	}
}

func TestDefaultWorkspaceWorkerRetriesTransientLookups(t *testing.T) {
	for _, test := range []struct {
		name    string
		gateway GatewayLookup
		reason  string
	}{
		{name: "gateway lookup fails", gateway: fakeGateway{serviceErr: trexerrors.GeneralError("database unavailable")}, reason: reasonGatewayLookupFailed},
		{name: "gateway OIDC not ready", gateway: fakeGateway{gateway: func() *gateways.Gateway { g := testGateway(); g.Oidc = nil; return g }()}, reason: reasonGatewayOIDCNotReady},
	} {
		t.Run(test.name, func(t *testing.T) {
			dao := newMemoryDAO()
			svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: testGateway()})
			result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser})
			if problem != nil {
				t.Fatalf("Create() problem = %#v", problem)
			}
			svc.gateways = test.gateway
			if _, err := svc.reconcileDefaultWorkspaces(t.Context()); err != nil {
				t.Fatalf("worker pass: %v", err)
			}
			row := dao.membership(result.Account.ID)
			if row == nil || row.status != defaultWorkspaceBootstrap.MembershipFailed || row.reason != test.reason {
				t.Fatalf("membership = %#v, want failed with reason %s", row, test.reason)
			}
		})
	}
}

func TestDefaultWorkspaceWorkerReportsMissingBootstrapService(t *testing.T) {
	dao := newMemoryDAO()
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: testGateway()})
	result, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser})
	if problem != nil {
		t.Fatalf("Create() problem = %#v", problem)
	}
	svc.bootstrap = nil
	if _, err := svc.reconcileDefaultWorkspaces(t.Context()); err != nil {
		t.Fatalf("worker pass: %v", err)
	}
	row := dao.membership(result.Account.ID)
	if row == nil || row.status != defaultWorkspaceBootstrap.MembershipFailed || row.reason != defaultWorkspaceBootstrap.ReasonBootstrapUnavailable {
		t.Fatalf("membership = %#v, want failed with the unavailable reason", row)
	}
}

// panickingBootstrap panics on AddMember, to prove that a panic in one attempt
// does not stop the pass.
type panickingBootstrap struct{ fakeDefaultWorkspaceBootstrap }

func (panickingBootstrap) Bootstrap(context.Context, defaultWorkspaceBootstrap.Input) *defaultWorkspaceBootstrap.APIError {
	panic("boom")
}

func TestDefaultWorkspaceWorkerRecoversFromAPanickingAttempt(t *testing.T) {
	dao := newMemoryDAO()
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &panickingBootstrap{}, fakeGateway{gateway: testGateway()})
	if _, problem := svc.Create(t.Context(), "gateway-id", "creator", CreateInput{Name: "bot", Role: RoleUser}); problem != nil {
		t.Fatalf("Create() problem = %#v", problem)
	}
	claimed, err := svc.reconcileDefaultWorkspaces(t.Context())
	if claimed != 1 || err == nil {
		t.Fatalf("worker pass = %d, %v; want the panic reported as an error", claimed, err)
	}
}

func TestListShowsDefaultWorkspaceOnlyForOpenShellUsers(t *testing.T) {
	dao := newMemoryDAO()
	now := time.Now().UTC()
	user := &OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "user", CreatedByUserID: "creator", Status: StatusReady, Role: RoleUser, CredentialType: CredentialTypeClientSecret, Subject: "sub-user", ExpiresAt: now.Add(time.Hour)}
	admin := &OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "admin", CreatedByUserID: "creator", Status: StatusReady, Role: RoleAdmin, CredentialType: CredentialTypeClientSecret, Subject: "sub-admin", ExpiresAt: now.Add(time.Hour)}
	untracked := &OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "untracked", CreatedByUserID: "creator", Status: StatusReady, Role: RoleUser, CredentialType: CredentialTypeClientSecret, Subject: "sub-untracked", ExpiresAt: now.Add(time.Hour)}
	revoked := &OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "revoked", CreatedByUserID: "creator", Status: StatusRevoked, Role: RoleUser, CredentialType: CredentialTypeClientSecret, Subject: "sub-revoked", ExpiresAt: now.Add(time.Hour)}
	expired := &OpenShellGatewayServiceAccount{GatewayID: "gateway-id", Name: "expired", CreatedByUserID: "creator", Status: StatusReady, Role: RoleUser, CredentialType: CredentialTypeClientSecret, Subject: "sub-expired", ExpiresAt: now.Add(-time.Minute)}
	dao.seed(user, admin, untracked, revoked, expired)
	for _, account := range []*OpenShellGatewayServiceAccount{user, admin, revoked, expired} {
		if err := dao.enqueueDefaultWorkspace(t.Context(), account.ID, "gateway-id", ""); err != nil {
			t.Fatal(err)
		}
	}
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: testGateway()})

	items, _, _, _, problem := svc.List(t.Context(), "gateway-id", "creator", ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "asc"})
	if problem != nil {
		t.Fatalf("List() problem = %#v", problem)
	}
	if len(items) != 5 {
		t.Fatalf("List() returned %d accounts, want 5", len(items))
	}
	for _, item := range items {
		switch item.Name {
		case "user":
			if item.DefaultWorkspace == nil || item.DefaultWorkspace.Status != defaultWorkspaceBootstrap.MembershipPending {
				t.Fatalf("user default workspace = %#v, want pending", item.DefaultWorkspace)
			}
		default:
			if item.DefaultWorkspace != nil {
				t.Fatalf("%s default workspace = %#v, want none", item.Name, item.DefaultWorkspace)
			}
		}
	}
}

// Verifies: GTW-BOOT-04.08
func TestRoleUpdateAndRevokeResponsesCarryDefaultWorkspace(t *testing.T) {
	dao := newMemoryDAO()
	now := time.Now().UTC()
	account := &OpenShellGatewayServiceAccount{
		GatewayID: "gateway-id", Name: "bot", CreatedByUserID: "creator", Status: StatusReady,
		Role: RoleUser, CredentialType: CredentialTypeClientSecret, KeycloakClientID: "client-id",
		KeycloakClientUUID: "client-uuid", Subject: "subject-id", ExpiresAt: now.Add(time.Hour),
	}
	dao.seed(account)
	if err := dao.enqueueDefaultWorkspace(t.Context(), account.ID, "gateway-id", ""); err != nil {
		t.Fatal(err)
	}
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: testGateway()})

	description := "deploy the main branch"
	updated, _, problem := svc.UpdateRole(t.Context(), "gateway-id", account.ID, "creator", RoleUpdateInput{Role: RoleUser, Description: &description})
	if problem != nil {
		t.Fatalf("UpdateRole() problem = %#v", problem)
	}
	if updated.DefaultWorkspace == nil || updated.DefaultWorkspace.Status != defaultWorkspaceBootstrap.MembershipPending {
		t.Fatalf("role-update default workspace = %#v, want pending", updated.DefaultWorkspace)
	}

	revoked, _, problem := svc.Revoke(t.Context(), "gateway-id", account.ID, "creator")
	if problem != nil {
		t.Fatalf("Revoke() problem = %#v", problem)
	}
	if revoked.DefaultWorkspace != nil {
		t.Fatalf("revoke default workspace = %#v, want none", revoked.DefaultWorkspace)
	}
}

// Verifies: GTW-BOOT-04.08
func TestRoleUpdateFailsWhenTheDefaultWorkspaceStateCannotBeRead(t *testing.T) {
	dao := newMemoryDAO()
	now := time.Now().UTC()
	account := &OpenShellGatewayServiceAccount{
		GatewayID: "gateway-id", Name: "bot", CreatedByUserID: "creator", Status: StatusReady,
		Role: RoleUser, CredentialType: CredentialTypeClientSecret, KeycloakClientID: "client-id",
		KeycloakClientUUID: "client-uuid", Subject: "subject-id", ExpiresAt: now.Add(time.Hour),
	}
	dao.seed(account)
	if err := dao.enqueueDefaultWorkspace(t.Context(), account.ID, "gateway-id", ""); err != nil {
		t.Fatal(err)
	}
	dao.statesErr = errors.New("connection reset")
	svc := newDefaultWorkspaceTestService(dao, &fakeKeycloak{configured: true}, &fakeDefaultWorkspaceBootstrap{}, fakeGateway{gateway: testGateway()})

	// A 500 rolls the request transaction back, so the caller is never told
	// that a change succeeded when the aborted transaction cannot commit it.
	description := "deploy the main branch"
	updated, _, problem := svc.UpdateRole(t.Context(), "gateway-id", account.ID, "creator", RoleUpdateInput{Role: RoleUser, Description: &description})
	if problem == nil || problem.Status != http.StatusInternalServerError || updated != nil {
		t.Fatalf("UpdateRole() account = %#v, problem = %#v, want a 500", updated, problem)
	}
}
