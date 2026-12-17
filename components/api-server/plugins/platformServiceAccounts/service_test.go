package platformServiceAccounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"gorm.io/gorm"
)

const testIssuer = "https://keycloak.example/realms/hypershell"

// memoryDao keeps records in maps. gateways stands in for the role-binding
// join that the SQL implementation runs.
type memoryDao struct {
	accounts map[string]*PlatformServiceAccount
	deleted  map[string]bool
	owners   map[string][]PlatformServiceAccountOwner
	gateways map[string][]AccountGateway
	// canAccess stands in for the per-gateway visibility join.
	canAccess func(callerUserID, gatewayID string) bool
	failSave  bool
	// users stands in for the users table that owner details join.
	users *fakeUsers
	// ownerQueries counts owner reads, to show that a page is one read.
	ownerQueries int
	// addOwnerFull makes AddOwner report a full account, as when a
	// concurrent add took the last place after the early limit check.
	addOwnerFull bool
	// federated and repositoryURLs stand in for the federated credential and
	// repositories tables; federationQueries counts their reads.
	federated         map[string][]FederatedCredential
	repositoryURLs    map[string]string
	federationQueries int
}

func newMemoryDao() *memoryDao {
	return &memoryDao{accounts: map[string]*PlatformServiceAccount{}, deleted: map[string]bool{}, owners: map[string][]PlatformServiceAccountOwner{}, gateways: map[string][]AccountGateway{}}
}

func (d *memoryDao) FederatedCredentials(_ context.Context, accountIDs ...string) (map[string][]FederatedCredential, error) {
	d.federationQueries++
	result := map[string][]FederatedCredential{}
	for _, id := range accountIDs {
		if credentials, ok := d.federated[id]; ok {
			result[id] = append([]FederatedCredential(nil), credentials...)
		}
	}
	return result, nil
}

func (d *memoryDao) RepositoryURLs(_ context.Context, repositoryIDs ...string) (map[string]string, error) {
	d.federationQueries++
	result := map[string]string{}
	for _, id := range repositoryIDs {
		if url, ok := d.repositoryURLs[id]; ok {
			result[id] = url
		}
	}
	return result, nil
}

func (d *memoryDao) NameExists(_ context.Context, name, exceptID string) (bool, error) {
	for id, account := range d.accounts {
		if !d.deleted[id] && id != exceptID && strings.EqualFold(account.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

func (d *memoryDao) Create(_ context.Context, account *PlatformServiceAccount) error {
	copied := *account
	copied.CreatedAt = time.Now().UTC()
	account.CreatedAt = copied.CreatedAt
	d.accounts[account.ID] = &copied
	return nil
}

func (d *memoryDao) Update(_ context.Context, account *PlatformServiceAccount) error {
	if d.failSave && account.Status == StatusReady && account.UserID != nil && d.accounts[account.ID].UserID == nil {
		return errors.New("save failed")
	}
	copied := *account
	d.accounts[account.ID] = &copied
	return nil
}

func (d *memoryDao) Get(_ context.Context, id string) (*PlatformServiceAccount, error) {
	account, ok := d.accounts[id]
	if !ok || d.deleted[id] {
		return nil, gorm.ErrRecordNotFound
	}
	copied := *account
	return &copied, nil
}

func (d *memoryDao) FindByUserID(_ context.Context, userID string) (*PlatformServiceAccount, error) {
	for id, account := range d.accounts {
		if !d.deleted[id] && account.UserID != nil && *account.UserID == userID {
			copied := *account
			return &copied, nil
		}
	}
	return nil, nil
}

func (d *memoryDao) List(ctx context.Context, options ListOptions) ([]PlatformServiceAccount, int64, error) {
	var result []PlatformServiceAccount
	for id, account := range d.accounts {
		if d.deleted[id] {
			continue
		}
		if options.VisibleToUserID != "" {
			owner, _ := d.IsOwner(ctx, id, options.VisibleToUserID)
			self := account.UserID != nil && *account.UserID == options.VisibleToUserID
			if !owner && !self {
				continue
			}
		}
		if options.CostCenter != "" && (account.CostCenter == nil || *account.CostCenter != options.CostCenter) {
			continue
		}
		result = append(result, *account)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, int64(len(result)), nil
}

func (d *memoryDao) ListUnconverged(_ context.Context, provisioningBefore time.Time, _ int) ([]PlatformServiceAccount, error) {
	var result []PlatformServiceAccount
	for id, account := range d.accounts {
		if d.deleted[id] {
			continue
		}
		if account.Status == StatusDegraded || account.Status == StatusDeleting ||
			(account.Status == StatusProvisioning && account.CreatedAt.Before(provisioningBefore)) {
			result = append(result, *account)
		}
	}
	return result, nil
}

func (d *memoryDao) SoftDelete(_ context.Context, account *PlatformServiceAccount) error {
	d.deleted[account.ID] = true
	return nil
}

func (d *memoryDao) matching(filter AccountGatewayFilter) (visible []AccountGateway, hidden int64) {
	visible = []AccountGateway{}
	for _, gateway := range d.gateways[filter.AccountUserID] {
		if filter.SoleOwner && !gateway.SoleOwner {
			continue
		}
		if filter.CallerReadsAll || (d.canAccess != nil && d.canAccess(filter.CallerUserID, gateway.ID)) {
			visible = append(visible, gateway)
		} else {
			hidden++
		}
	}
	return visible, hidden
}

func (d *memoryDao) CountAccountGateways(_ context.Context, filter AccountGatewayFilter) (int64, int64, error) {
	visible, hidden := d.matching(filter)
	return int64(len(visible)), hidden, nil
}

func (d *memoryDao) ListAccountGateways(_ context.Context, filter AccountGatewayFilter, offset, limit int) ([]AccountGateway, error) {
	visible, _ := d.matching(filter)
	if limit <= 0 {
		return visible, nil
	}
	if offset >= len(visible) {
		return []AccountGateway{}, nil
	}
	return visible[offset:min(offset+limit, len(visible))], nil
}

func soleOwned(ids ...string) []AccountGateway {
	gateways := make([]AccountGateway, 0, len(ids))
	for _, id := range ids {
		gateways = append(gateways, AccountGateway{ID: id, Name: "name-" + id, Role: "owner", SoleOwner: true})
	}
	return gateways
}

func (d *memoryDao) IsOwner(_ context.Context, accountID, userID string) (bool, error) {
	for _, owner := range d.owners[accountID] {
		if owner.UserID == userID {
			return true, nil
		}
	}
	return false, nil
}

func (d *memoryDao) Owners(_ context.Context, accountIDs ...string) ([]Owner, error) {
	d.ownerQueries++
	ids := append([]string(nil), accountIDs...)
	sort.Strings(ids)
	owners := []Owner{}
	for _, id := range ids {
		for _, owner := range d.owners[id] {
			record := d.users.record(owner.UserID)
			owners = append(owners, Owner{
				ServiceAccountID: owner.ServiceAccountID, UserID: owner.UserID, Username: record.Username,
				Name: record.Name, Email: record.Email, CreatedAt: owner.CreatedAt,
			})
		}
	}
	return owners, nil
}

func (d *memoryDao) FirstOwners(ctx context.Context, perAccount int, accountIDs ...string) ([]Owner, error) {
	all, err := d.Owners(ctx, accountIDs...)
	if err != nil {
		return nil, err
	}
	kept := []Owner{}
	perID := map[string]int{}
	for _, owner := range all {
		if perID[owner.ServiceAccountID] < perAccount {
			kept = append(kept, owner)
			perID[owner.ServiceAccountID]++
		}
	}
	return kept, nil
}

func (d *memoryDao) CountOwners(_ context.Context, accountID string) (int64, error) {
	return int64(len(d.owners[accountID])), nil
}

func (d *memoryDao) IsOwnerUsername(_ context.Context, accountID, username string) (bool, error) {
	for _, owner := range d.owners[accountID] {
		if strings.EqualFold(d.users.record(owner.UserID).Username, username) {
			return true, nil
		}
	}
	return false, nil
}

func (d *memoryDao) AddOwner(ctx context.Context, accountID, userID string, maxOwners int) (bool, bool, error) {
	if owner, _ := d.IsOwner(ctx, accountID, userID); owner {
		return false, false, nil
	}
	if d.addOwnerFull || len(d.owners[accountID]) >= maxOwners {
		return false, true, nil
	}
	d.owners[accountID] = append(d.owners[accountID], PlatformServiceAccountOwner{ServiceAccountID: accountID, UserID: userID, CreatedAt: time.Now().UTC()})
	return true, false, nil
}

func (d *memoryDao) IsAccountUsername(_ context.Context, username string) (bool, error) {
	for _, account := range d.accounts {
		if account.UserID != nil && strings.EqualFold(d.users.record(*account.UserID).Username, username) {
			return true, nil
		}
	}
	return false, nil
}

func (d *memoryDao) RemoveOwner(ctx context.Context, accountID, userID string) (bool, bool, error) {
	owner, _ := d.IsOwner(ctx, accountID, userID)
	if !owner {
		return false, false, nil
	}
	if len(d.owners[accountID]) <= 1 {
		return false, true, nil
	}
	var kept []PlatformServiceAccountOwner
	for _, existing := range d.owners[accountID] {
		if existing.UserID != userID {
			kept = append(kept, existing)
		}
	}
	d.owners[accountID] = kept
	return true, false, nil
}

type fakeProvisioner struct {
	provisionErr error
	enableErr    error
	deleteErr    error
	specs        []ProvisioningSpec
	enabled      map[string]bool
	deletedIDs   []string
	secrets      int
}

func (p *fakeProvisioner) Configured() bool { return true }

func (p *fakeProvisioner) Provision(_ context.Context, spec ProvisioningSpec) (*Provisioned, error) {
	p.specs = append(p.specs, spec)
	if p.provisionErr != nil {
		return nil, p.provisionErr
	}
	p.secrets++
	return &Provisioned{
		ClientUUID: "uuid-" + spec.ServiceAccountID, ClientID: spec.ClientID, ClientSecret: "secret-1",
		Subject: "subject-" + spec.ServiceAccountID, Username: "service-account-" + strings.ToLower(spec.ClientID),
	}, nil
}

func (p *fakeProvisioner) RegenerateSecret(_ context.Context, _, _ string) (string, error) {
	p.secrets++
	return "secret-2", nil
}

func (p *fakeProvisioner) SetEnabled(_ context.Context, _, serviceAccountID string, enabled bool) error {
	if p.enableErr != nil {
		return p.enableErr
	}
	if p.enabled == nil {
		p.enabled = map[string]bool{}
	}
	p.enabled[serviceAccountID] = enabled
	return nil
}

func (p *fakeProvisioner) Delete(_ context.Context, _, serviceAccountID string) error {
	if p.deleteErr != nil {
		return p.deleteErr
	}
	p.deletedIDs = append(p.deletedIDs, serviceAccountID)
	return nil
}

type fakeBindings struct {
	roles    map[string][]string
	gateways map[string][]string
	revoked  []string
}

func (b *fakeBindings) FindBindingsByUserID(_ context.Context, userID string) ([]rbac.BindingSummary, error) {
	var result []rbac.BindingSummary
	for _, role := range b.roles[userID] {
		result = append(result, rbac.BindingSummary{RoleName: role, Scope: "global"})
	}
	for _, gatewayID := range b.gateways[userID] {
		id := gatewayID
		result = append(result, rbac.BindingSummary{RoleName: "gateway:admin", Scope: "gateway", GatewayID: &id})
	}
	return result, nil
}

func (b *fakeBindings) RevokeGatewayAccess(_ context.Context, userID string, gatewayID string) (int, *trexerrors.ServiceError) {
	b.revoked = append(b.revoked, gatewayID)
	var kept []string
	for _, id := range b.gateways[userID] {
		if id != gatewayID {
			kept = append(kept, id)
		}
	}
	b.gateways[userID] = kept
	return 1, nil
}

func (b *fakeBindings) SyncJWTRoles(_ context.Context, userID string, jwtRoles []string) error {
	b.roles[userID] = jwtRoles
	return nil
}

type fakeUsers struct {
	byUsername map[string]string
	// records holds the user records by ID. A user ID without a record, such
	// as "dana", reads as a record whose username is the ID.
	records map[string]users.User
	upserts int
}

func (u *fakeUsers) record(id string) users.User {
	if record, ok := u.records[id]; ok {
		return record
	}
	return users.User{Username: id}
}

func (u *fakeUsers) Get(_ context.Context, id string) (*users.User, *trexerrors.ServiceError) {
	if id == "missing" {
		return nil, trexerrors.NotFound("no user")
	}
	return &users.User{}, nil
}

func (u *fakeUsers) UpsertByUsername(_ context.Context, username string, email *string, name *string) (string, error) {
	u.upserts++
	if u.byUsername == nil {
		u.byUsername = map[string]string{}
	}
	if u.records == nil {
		u.records = map[string]users.User{}
	}
	if _, ok := u.byUsername[username]; !ok {
		u.byUsername[username] = "user-of-" + username
	}
	id := u.byUsername[username]
	u.records[id] = users.User{Username: username, Email: email, Name: name}
	return id, nil
}

// fakeDirectory is the Keycloak realm directory projection.
type fakeDirectory struct {
	users []directory.User
	err   error
	// resolves counts Resolve calls, to show that a rejected username is not
	// looked up.
	resolves int
}

func (d *fakeDirectory) Search(_ context.Context, query string, limit int) ([]directory.User, error) {
	if d.err != nil {
		return nil, d.err
	}
	var found []directory.User
	for _, user := range d.users {
		if strings.Contains(user.Username, query) && len(found) < limit {
			found = append(found, user)
		}
	}
	return found, nil
}

func (d *fakeDirectory) Resolve(_ context.Context, username string) (directory.User, bool, error) {
	d.resolves++
	if d.err != nil {
		return directory.User{}, false, d.err
	}
	for _, user := range d.users {
		if strings.EqualFold(user.Username, username) {
			return user, true, nil
		}
	}
	return directory.User{}, false, nil
}

func (d *fakeDirectory) ResolveMany(context.Context, []string) ([]directory.User, error) {
	return nil, errors.New("not used")
}

type noopLocks struct{}

func (noopLocks) NewAdvisoryLock(context.Context, string, db.LockType) (string, error) {
	return "lock", nil
}
func (noopLocks) NewNonBlockingLock(context.Context, string, db.LockType) (string, bool, error) {
	return "lock", true, nil
}
func (noopLocks) Unlock(context.Context, string) {}

type fixture struct {
	dao         *memoryDao
	provisioner *fakeProvisioner
	bindings    *fakeBindings
	users       *fakeUsers
	directory   *fakeDirectory
	service     Service
}

// newFixture gives "dana" and "lee" gateway:creator, "root" platform:admin,
// and "nobody" no role.
func newFixture() *fixture {
	f := &fixture{
		dao: newMemoryDao(), provisioner: &fakeProvisioner{}, users: &fakeUsers{}, directory: &fakeDirectory{},
		bindings: &fakeBindings{roles: map[string][]string{"dana": {"gateway:creator"}, "lee": {"gateway:creator"}, "root": {"platform:admin"}}, gateways: map[string][]string{}},
	}
	f.dao.canAccess = func(callerUserID, gatewayID string) bool {
		for _, id := range f.bindings.gateways[callerUserID] {
			if id == gatewayID {
				return true
			}
		}
		return false
	}
	f.dao.users = f.users
	f.service = NewService(f.dao, f.bindings, f.users, f.provisioner, f.directory, noopLocks{}, testIssuer+"/")
	return f
}

func (f *fixture) create(t *testing.T, userID, name string) *SecretResult {
	t.Helper()
	result, problem := f.service.Create(context.Background(), userID, CreateInput{Name: name})
	if problem != nil {
		t.Fatalf("create %q as %q: %v (%s)", name, userID, problem, problem.Code)
	}
	return result
}

func wantProblem(t *testing.T, problem *APIError, status int, code string) {
	t.Helper()
	if problem == nil || problem.Status != status || problem.Code != code {
		t.Fatalf("problem = %#v, want %d %s", problem, status, code)
	}
}

func TestCreateProvisionsOneClientAndMakesTheCreatorTheFirstOwner(t *testing.T) {
	f := newFixture()
	costCenter := "cc-1042"
	result, problem := f.service.Create(context.Background(), "dana", CreateInput{Name: " fleet-bot ", CostCenter: &costCenter})
	if problem != nil {
		t.Fatalf("create: %v", problem)
	}
	account := result.Account
	if account.Name != "fleet-bot" || account.Status != StatusReady || account.KeycloakClientID != "hs-psa-"+account.ID {
		t.Fatalf("account = %#v", account)
	}
	if len(f.provisioner.specs) != 1 || f.provisioner.specs[0].ClientID != account.KeycloakClientID || f.provisioner.specs[0].ExpectedIssuer != testIssuer {
		t.Fatalf("provisioning specs = %#v", f.provisioner.specs)
	}
	wantUser := f.users.byUsername["service-account-"+strings.ToLower(account.KeycloakClientID)]
	if account.UserID == nil || *account.UserID != wantUser || wantUser == "" {
		t.Fatalf("account user = %v, want the user created from the Keycloak service-account username", account.UserID)
	}
	if owner, _ := f.dao.IsOwner(context.Background(), account.ID, "dana"); !owner {
		t.Fatal("the creator is not the first owner")
	}
	credential := result.Credential
	if credential.ClientSecret != "secret-1" || credential.ManagementScope != ManagementScope ||
		credential.TokenEndpoint != testIssuer+"/protocol/openid-connect/token" || credential.GrantType != "client_credentials" {
		t.Fatalf("credential = %#v", credential)
	}
	stored, _ := json.Marshal(f.dao.accounts[account.ID])
	if strings.Contains(string(stored), "secret-1") {
		t.Fatalf("the stored record contains the client secret: %s", stored)
	}
}

// Verifies: PLAT-PSA-02.02
func TestCreateRequiresGatewayCreatorOrPlatformAdmin(t *testing.T) {
	f := newFixture()
	_, problem := f.service.Create(context.Background(), "nobody", CreateInput{Name: "fleet-bot"})
	wantProblem(t, problem, http.StatusForbidden, "forbidden")
	if len(f.provisioner.specs) != 0 || len(f.dao.accounts) != 0 {
		t.Fatal("a refused create reached Keycloak or stored a record")
	}
	f.create(t, "root", "admin-made")
}

func TestServiceAccountCannotCreateServiceAccounts(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.bindings.roles[*account.UserID] = []string{"gateway:creator"}
	_, problem := f.service.Create(context.Background(), *account.UserID, CreateInput{Name: "helper-bot"})
	wantProblem(t, problem, http.StatusForbidden, "service_account_cannot_create_service_accounts")
}

// Verifies: PLAT-PSA-03.01
func TestSecretIsReturnedOnceWithCacheProtection(t *testing.T) {
	f := newFixture()
	handler := NewHandler(f.service)
	request := httptest.NewRequest(http.MethodPost, "/api/hypershell/v1/platform_service_accounts", bytes.NewBufferString(`{"name":"fleet-bot"}`))
	request = request.WithContext(context.WithValue(request.Context(), rbac.ContextUserIDKey, "dana"))
	recorder := httptest.NewRecorder()
	handler.Create(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "no-store" || recorder.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("cache headers = %#v", recorder.Header())
	}
	var created struct {
		ID         string `json:"id"`
		Credential struct {
			ClientSecret string `json:"client_secret"`
		} `json:"credential"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Credential.ClientSecret != "secret-1" {
		t.Fatalf("create response has no client secret: %s", recorder.Body.String())
	}

	for _, target := range []string{"/api/hypershell/v1/platform_service_accounts/" + created.ID, "/api/hypershell/v1/platform_service_accounts"} {
		request = httptest.NewRequest(http.MethodGet, target, nil)
		request = request.WithContext(context.WithValue(request.Context(), rbac.ContextUserIDKey, "dana"))
		recorder = httptest.NewRecorder()
		if strings.HasSuffix(target, created.ID) {
			handler.Get(recorder, mux.SetURLVars(request, map[string]string{"id": created.ID}))
		} else {
			handler.List(recorder, request)
		}
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d", target, recorder.Code)
		}
		if body := recorder.Body.String(); strings.Contains(body, "secret-1") || strings.Contains(body, "client_secret") {
			t.Fatalf("GET %s leaked the client secret: %s", target, body)
		}
	}
}

func TestProvisioningFailureReturnsNoSecretAndFreesTheName(t *testing.T) {
	f := newFixture()
	f.provisioner.provisionErr = errors.New("keycloak down")
	result, problem := f.service.Create(context.Background(), "dana", CreateInput{Name: "fleet-bot"})
	wantProblem(t, problem, http.StatusServiceUnavailable, "keycloak_provisioning_failed")
	if result != nil {
		t.Fatal("a failed create returned a result")
	}
	f.provisioner.provisionErr = nil
	f.create(t, "dana", "fleet-bot")
}

func TestCreateDeletesTheClientWhenTheRecordCannotBeCompleted(t *testing.T) {
	f := newFixture()
	f.dao.failSave = true
	result, problem := f.service.Create(context.Background(), "dana", CreateInput{Name: "fleet-bot"})
	wantProblem(t, problem, http.StatusInternalServerError, "internal_error")
	if result != nil {
		t.Fatal("a secret was returned for a record that was not saved")
	}
	if len(f.provisioner.deletedIDs) != 1 {
		t.Fatalf("deleted clients = %v, want the unusable client removed", f.provisioner.deletedIDs)
	}
}

func TestNameIsUniqueAmongLiveAccounts(t *testing.T) {
	f := newFixture()
	f.create(t, "dana", "fleet-bot")
	_, problem := f.service.Create(context.Background(), "lee", CreateInput{Name: "Fleet-Bot"})
	wantProblem(t, problem, http.StatusConflict, "service_account_name_exists")
}

// Verifies: PLAT-PSA-06.02
func TestNonOwnerCannotSeeTheAccount(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	_, problem := f.service.Get(context.Background(), "lee", account.ID)
	wantProblem(t, problem, http.StatusNotFound, "not_found")
	items, total, problem := f.service.List(context.Background(), "lee", ListOptions{Page: 1, Size: 20})
	if problem != nil || total != 0 || len(items) != 0 {
		t.Fatalf("non-owner list = %d items, total %d, problem %v", len(items), total, problem)
	}
	if _, problem = f.service.Get(context.Background(), "root", account.ID); problem != nil {
		t.Fatalf("platform:admin cannot read the account: %v", problem)
	}
	items, total, _ = f.service.List(context.Background(), "root", ListOptions{Page: 1, Size: 20})
	if total != 1 || len(items) != 1 {
		t.Fatalf("platform:admin list = %d items, total %d", len(items), total)
	}
}

// Verifies: PLAT-PSA-06.01
func TestAccountCanReadButNotManageItself(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	self := *account.UserID
	if _, problem := f.service.Get(context.Background(), self, account.ID); problem != nil {
		t.Fatalf("the account cannot read its own record: %v", problem)
	}
	const code = "service_account_cannot_manage_itself"
	name := "renamed"
	_, problem := f.service.Update(context.Background(), self, account.ID, UpdateInput{Name: &name})
	wantProblem(t, problem, http.StatusForbidden, code)
	_, problem = f.service.RegenerateSecret(context.Background(), self, account.ID)
	wantProblem(t, problem, http.StatusForbidden, code)
	_, _, problem = f.service.SetEnabled(context.Background(), self, account.ID, false)
	wantProblem(t, problem, http.StatusForbidden, code)
	_, _, problem = f.service.Delete(context.Background(), self, account.ID)
	wantProblem(t, problem, http.StatusForbidden, code)
	_, problem = f.service.AddOwner(context.Background(), self, account.ID, "lee")
	wantProblem(t, problem, http.StatusForbidden, code)
	if f.provisioner.secrets != 1 || len(f.provisioner.deletedIDs) != 0 {
		t.Fatal("a refused self-management call reached Keycloak")
	}
}

// Verifies: PLAT-PSA-05.02
func TestLastOwnerCannotBeRemoved(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	problem := f.service.RemoveOwner(context.Background(), "dana", account.ID, "dana")
	wantProblem(t, problem, http.StatusConflict, "service_account_last_owner")

	if _, problem := f.service.AddOwner(context.Background(), "dana", account.ID, "lee"); problem != nil {
		t.Fatalf("add owner: %v", problem)
	}
	if problem := f.service.RemoveOwner(context.Background(), "dana", account.ID, "dana"); problem != nil {
		t.Fatalf("remove a non-last owner: %v", problem)
	}
	// dana is no longer an owner, so the account is hidden from her.
	_, problem = f.service.Get(context.Background(), "dana", account.ID)
	wantProblem(t, problem, http.StatusNotFound, "not_found")
	problem = f.service.RemoveOwner(context.Background(), "lee", account.ID, "lee")
	wantProblem(t, problem, http.StatusConflict, "service_account_last_owner")
}

func TestOwnerMustBeAnExistingHumanUser(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	other := f.create(t, "dana", "other-bot").Account
	_, problem := f.service.AddOwner(context.Background(), "dana", account.ID, *other.UserID)
	wantProblem(t, problem, http.StatusBadRequest, "invalid_request")
	_, problem = f.service.AddOwner(context.Background(), "dana", account.ID, "missing")
	wantProblem(t, problem, http.StatusBadRequest, "invalid_request")
}

func TestRegenerateReturnsANewSecretOnce(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	result, problem := f.service.RegenerateSecret(context.Background(), "dana", account.ID)
	if problem != nil {
		t.Fatalf("regenerate: %v", problem)
	}
	if result.Credential.ClientSecret != "secret-2" || result.Credential.ClientID != account.KeycloakClientID {
		t.Fatalf("credential = %#v", result.Credential)
	}
	if result.Account.SecretGeneratedAt == nil || !result.Account.SecretGeneratedAt.After(*account.SecretGeneratedAt) && !result.Account.SecretGeneratedAt.Equal(*account.SecretGeneratedAt) {
		t.Fatalf("secret_generated_at = %v", result.Account.SecretGeneratedAt)
	}
}

func TestDisableAndEnableConvergeOrStayPending(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account

	disabled, complete, problem := f.service.SetEnabled(context.Background(), "dana", account.ID, false)
	if problem != nil || !complete || disabled.Status != StatusDisabled || disabled.DisabledAt == nil || f.provisioner.enabled[account.ID] {
		t.Fatalf("disable = %#v, complete %v, problem %v", disabled, complete, problem)
	}
	// Idempotent: a second disable keeps the first timestamp.
	again, complete, problem := f.service.SetEnabled(context.Background(), "dana", account.ID, false)
	if problem != nil || !complete || !again.DisabledAt.Equal(*disabled.DisabledAt) {
		t.Fatalf("second disable = %#v, complete %v, problem %v", again, complete, problem)
	}

	// Keycloak is down: the request is stored and reported as pending.
	f.provisioner.enableErr = errors.New("keycloak down")
	pending, complete, problem := f.service.SetEnabled(context.Background(), "dana", account.ID, true)
	if problem != nil || complete || pending.Status != StatusDegraded || pending.DisabledAt != nil {
		t.Fatalf("pending enable = %#v, complete %v, problem %v", pending, complete, problem)
	}
	if f.provisioner.enabled[account.ID] {
		t.Fatal("the client was enabled although Keycloak failed")
	}

	// Reconciliation finishes it once Keycloak is back.
	f.provisioner.enableErr = nil
	if err := f.service.ReconcileOnce(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	converged, _ := f.dao.Get(context.Background(), account.ID)
	if converged.Status != StatusReady || !f.provisioner.enabled[account.ID] || converged.LastError != nil {
		t.Fatalf("after reconcile = %#v, enabled %v", converged, f.provisioner.enabled[account.ID])
	}
}

// Verifies: PLAT-PSA-13.01
func TestSoleGatewayOwnerCannotBeDeleted(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.dao.gateways[*account.UserID] = soleOwned("gw-auto")
	f.bindings.gateways["dana"] = []string{"gw-auto"}
	_, _, problem := f.service.Delete(context.Background(), "dana", account.ID)
	wantProblem(t, problem, http.StatusConflict, "service_account_sole_gateway_owner")
	if !strings.Contains(problem.Message, "gw-auto") {
		t.Fatalf("message does not name the gateway: %q", problem.Message)
	}
	if ids, _ := problem.Fields["gateway_ids"].([]string); len(ids) != 1 || ids[0] != "gw-auto" || problem.Fields["hidden_count"] != int64(0) {
		t.Fatalf("fields = %#v", problem.Fields)
	}
	stored, err := f.dao.Get(context.Background(), account.ID)
	if err != nil || stored.Status != StatusReady || len(f.provisioner.deletedIDs) != 0 {
		t.Fatalf("a refused delete changed the account: %#v, %v", stored, err)
	}
}

// Verifies: PLAT-PSA-13.03, PLAT-PSA-13.04
func TestDeletionRefusalCountsGatewaysTheCallerCannotAccess(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.dao.gateways[*account.UserID] = soleOwned("gw-auto", "gw-ci")
	f.bindings.gateways["dana"] = []string{"gw-auto"}

	_, _, problem := f.service.Delete(context.Background(), "dana", account.ID)
	wantProblem(t, problem, http.StatusConflict, "service_account_sole_gateway_owner")
	if ids, _ := problem.Fields["gateway_ids"].([]string); len(ids) != 1 || ids[0] != "gw-auto" || problem.Fields["hidden_count"] != int64(1) {
		t.Fatalf("fields = %#v", problem.Fields)
	}
	if strings.Contains(problem.Message, "gw-ci") || !strings.Contains(problem.Message, "1 other gateway that you cannot access") {
		t.Fatalf("reason discloses or omits the hidden gateway: %q", problem.Message)
	}

	_, _, problem = f.service.Delete(context.Background(), "root", account.ID)
	wantProblem(t, problem, http.StatusConflict, "service_account_sole_gateway_owner")
	if ids, _ := problem.Fields["gateway_ids"].([]string); len(ids) != 2 || ids[0] != "gw-auto" || ids[1] != "gw-ci" || problem.Fields["hidden_count"] != int64(0) {
		t.Fatalf("platform admin fields = %#v", problem.Fields)
	}

	// An owner who can access none of them still learns how many there are.
	f.bindings.gateways["dana"] = nil
	_, _, problem = f.service.Delete(context.Background(), "dana", account.ID)
	wantProblem(t, problem, http.StatusConflict, "service_account_sole_gateway_owner")
	if ids, _ := problem.Fields["gateway_ids"].([]string); len(ids) != 0 || ids == nil || problem.Fields["hidden_count"] != int64(2) {
		t.Fatalf("fields with nothing visible = %#v", problem.Fields)
	}
}

// Verifies: PLAT-PSA-19.01, PLAT-PSA-19.02, PLAT-PSA-19.04, PLAT-PSA-19.05, PLAT-PSA-19.06
func TestGatewaysListsOnlyTheGatewaysTheCallerCanAccess(t *testing.T) {
	f := newFixture()
	ctx := context.Background()
	account := f.create(t, "dana", "fleet-bot").Account

	empty, problem := f.service.Gateways(ctx, "dana", account.ID, GatewayListOptions{Page: 1, Size: 20})
	if problem != nil || len(empty.Items) != 0 || empty.Total != 0 || empty.HiddenCount != 0 {
		t.Fatalf("new account gateways = %#v, %v", empty, problem)
	}

	f.dao.gateways[*account.UserID] = []AccountGateway{
		{ID: "gw-1", Name: "gw-alpha", Role: "user"},
		{ID: "gw-2", Name: "gw-auto", Role: "owner", SoleOwner: true},
		{ID: "gw-3", Name: "gw-beta", Role: "user"},
		{ID: "gw-4", Name: "gw-ci", Role: "owner", SoleOwner: true},
	}
	f.bindings.gateways["dana"] = []string{"gw-1", "gw-2"}

	page, problem := f.service.Gateways(ctx, "dana", account.ID, GatewayListOptions{Page: 1, Size: 20})
	if problem != nil || page.Total != 2 || page.HiddenCount != 2 || len(page.Items) != 2 || page.Items[0].ID != "gw-1" || page.Items[1].ID != "gw-2" {
		t.Fatalf("owner page = %#v, %v", page, problem)
	}

	sole, problem := f.service.Gateways(ctx, "dana", account.ID, GatewayListOptions{Page: 1, Size: 20, SoleOwner: true})
	if problem != nil || sole.Total != 1 || sole.HiddenCount != 1 || sole.Items[0].ID != "gw-2" {
		t.Fatalf("sole-owner page = %#v, %v", sole, problem)
	}

	second, problem := f.service.Gateways(ctx, "root", account.ID, GatewayListOptions{Page: 2, Size: 3})
	if problem != nil || second.Total != 4 || second.HiddenCount != 0 || len(second.Items) != 1 || second.Items[0].ID != "gw-4" {
		t.Fatalf("platform admin second page = %#v, %v", second, problem)
	}

	beyond, problem := f.service.Gateways(ctx, "root", account.ID, GatewayListOptions{Page: 9, Size: 3})
	if problem != nil || beyond.Total != 4 || len(beyond.Items) != 0 {
		t.Fatalf("page beyond the end = %#v, %v", beyond, problem)
	}

	// lee owns gw-1 too, but not the account.
	f.bindings.gateways["lee"] = []string{"gw-1"}
	_, problem = f.service.Gateways(ctx, "lee", account.ID, GatewayListOptions{Page: 1, Size: 20})
	wantProblem(t, problem, http.StatusNotFound, "not_found")
}

func TestGatewaysHandlerValidatesTheQueryAndShapesTheResponse(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.dao.gateways[*account.UserID] = soleOwned("gw-auto")
	router := mux.NewRouter()
	router.HandleFunc("/platform_service_accounts/{id}/gateways", NewHandler(f.service).ListGateways).Methods(http.MethodGet)

	// A page far beyond the end is empty, even when the offset would overflow.
	huge := httptest.NewRequest(http.MethodGet, "/platform_service_accounts/"+account.ID+"/gateways?page=9223372036854775807", nil)
	huge = huge.WithContext(context.WithValue(huge.Context(), rbac.ContextUserIDKey, "root"))
	hugeRecorder := httptest.NewRecorder()
	router.ServeHTTP(hugeRecorder, huge)
	if hugeRecorder.Code != http.StatusOK || !strings.Contains(hugeRecorder.Body.String(), `"items":[]`) {
		t.Fatalf("huge page: status = %d, body %s", hugeRecorder.Code, hugeRecorder.Body.String())
	}

	for _, query := range []string{"sole_owner=yes", "size=0", "size=101", "page=0"} {
		request := httptest.NewRequest(http.MethodGet, "/platform_service_accounts/"+account.ID+"/gateways?"+query, nil)
		request = request.WithContext(context.WithValue(request.Context(), rbac.ContextUserIDKey, "root"))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d", query, recorder.Code)
		}
	}

	request := httptest.NewRequest(http.MethodGet, "/platform_service_accounts/"+account.ID+"/gateways?sole_owner=true", nil)
	request = request.WithContext(context.WithValue(request.Context(), rbac.ContextUserIDKey, "root"))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	items, _ := body["items"].([]any)
	if body["page"] != float64(1) || body["size"] != float64(20) || body["total"] != float64(1) || body["hidden_count"] != float64(0) || len(items) != 1 {
		t.Fatalf("body = %v", body)
	}
	item, _ := items[0].(map[string]any)
	if item["id"] != "gw-auto" || item["name"] != "name-gw-auto" || item["role"] != "owner" || item["sole_owner"] != true {
		t.Fatalf("item = %v", item)
	}
}

// Verifies: PLAT-PSA-13.02
func TestDeleteRemovesBindingsAndClientAndKeepsTheUser(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.dao.gateways[*account.UserID] = soleOwned("gw-auto")
	if _, _, problem := f.service.Delete(context.Background(), "dana", account.ID); problem == nil {
		t.Fatal("delete succeeded while the account solely owned a gateway")
	}
	// Ownership of gw-auto is now shared.
	delete(f.dao.gateways, *account.UserID)
	f.bindings.roles[*account.UserID] = []string{"gateway:creator"}
	f.bindings.gateways[*account.UserID] = []string{"gw-auto", "gw-team"}

	_, complete, problem := f.service.Delete(context.Background(), "dana", account.ID)
	if problem != nil || !complete {
		t.Fatalf("delete complete = %v, problem %v", complete, problem)
	}
	if left, _ := f.bindings.FindBindingsByUserID(context.Background(), *account.UserID); len(left) != 0 || len(f.bindings.revoked) != 2 {
		t.Fatalf("role bindings left %v, revoked gateways %v", left, f.bindings.revoked)
	}
	if len(f.provisioner.deletedIDs) != 1 || f.provisioner.enabled[account.ID] {
		t.Fatalf("deleted clients %v, enabled %v", f.provisioner.deletedIDs, f.provisioner.enabled[account.ID])
	}
	if _, err := f.dao.Get(context.Background(), account.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("the record is still readable: %v", err)
	}
	if len(f.users.byUsername) != 1 {
		t.Fatal("the account user record was removed")
	}
}

func TestDeleteStaysPendingAndReconciliationFinishesIt(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.provisioner.deleteErr = errors.New("keycloak down")
	pending, complete, problem := f.service.Delete(context.Background(), "dana", account.ID)
	if problem != nil || complete || pending.Status != StatusDeleting {
		t.Fatalf("pending delete = %#v, complete %v, problem %v", pending, complete, problem)
	}
	if err := f.service.ReconcileOnce(context.Background()); err == nil {
		t.Fatal("reconcile reported success while Keycloak still fails")
	}
	f.provisioner.deleteErr = nil
	if err := f.service.ReconcileOnce(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, err := f.dao.Get(context.Background(), account.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("the record survived reconciliation: %v", err)
	}
}

// Verifies: PLAT-PSA-14.04
func TestInvalidCostCenterIsRejectedAndTheStoredValueStays(t *testing.T) {
	f := newFixture()
	costCenter := "cc-1042"
	result, problem := f.service.Create(context.Background(), "dana", CreateInput{Name: "fleet-bot", CostCenter: &costCenter})
	if problem != nil {
		t.Fatalf("create: %v", problem)
	}
	invalid := "cc 1042/eu"
	_, problem = f.service.Update(context.Background(), "dana", result.Account.ID, UpdateInput{CostCenter: &invalid})
	wantProblem(t, problem, http.StatusBadRequest, "invalid_request")
	stored, _ := f.dao.Get(context.Background(), result.Account.ID)
	if stored.CostCenter == nil || *stored.CostCenter != "cc-1042" {
		t.Fatalf("stored cost center = %v", stored.CostCenter)
	}
	_, problem = f.service.Create(context.Background(), "dana", CreateInput{Name: "other", CostCenter: &invalid})
	wantProblem(t, problem, http.StatusBadRequest, "invalid_request")
}

func TestUpdateChangesClearsAndFiltersCostCenter(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	f.create(t, "dana", "other-bot")
	costCenter, empty := "cc-2000", ""
	updated, problem := f.service.Update(context.Background(), "dana", account.ID, UpdateInput{CostCenter: &costCenter})
	if problem != nil || updated.CostCenter == nil || *updated.CostCenter != "cc-2000" {
		t.Fatalf("update = %#v, problem %v", updated, problem)
	}
	items, total, _ := f.service.List(context.Background(), "dana", ListOptions{Page: 1, Size: 20, CostCenter: "cc-2000"})
	if total != 1 || len(items) != 1 || items[0].ID != account.ID {
		t.Fatalf("cost-center filter returned %d items", len(items))
	}
	cleared, problem := f.service.Update(context.Background(), "dana", account.ID, UpdateInput{CostCenter: &empty})
	if problem != nil || cleared.CostCenter != nil || cleared.Name != "fleet-bot" {
		t.Fatalf("clear = %#v, problem %v", cleared, problem)
	}
}

func TestHandlerRejectsUnknownFieldsAndMapsPendingToAccepted(t *testing.T) {
	f := newFixture()
	handler := NewHandler(f.service)
	as := func(request *http.Request, userID string) *http.Request {
		return request.WithContext(context.WithValue(request.Context(), rbac.ContextUserIDKey, userID))
	}
	recorder := httptest.NewRecorder()
	handler.Create(recorder, as(httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"name":"x","role":"platform:admin"}`)), "dana"))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", recorder.Code)
	}

	account := f.create(t, "dana", "fleet-bot").Account
	f.provisioner.enableErr = errors.New("keycloak down")
	recorder = httptest.NewRecorder()
	request := mux.SetURLVars(as(httptest.NewRequest(http.MethodPost, "/", nil), "dana"), map[string]string{"id": account.ID})
	handler.Disable(recorder, request)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("pending disable status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}
