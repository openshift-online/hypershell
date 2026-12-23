package repositories

// Test doubles of the repository verification tests (PLAT-DATA-37 to
// PLAT-DATA-43). They are in package repositories so the tests reach the
// handler, the access rules, and the owner check of the package. Every name
// starts with "vf" to stay apart from the doubles of grpc_handler_test.go.

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// vfInstance is the instance URL of the verification tests.
const vfInstance = "https://hypershell.example.com"

var (
	vfShaC1 = strings.Repeat("a", 40)
	vfShaC2 = strings.Repeat("b", 40)
)

// vfSettings installs the verification settings for one test and restores
// the previous settings when it ends.
func vfSettings(t *testing.T, mode repoverify.Mode, instanceURL string) {
	t.Helper()
	prev := repoverify.Current()
	repoverify.SetCurrent(repoverify.Settings{
		ConfiguredMode: mode,
		InstanceURL:    instanceURL,
		GitHubAPIBase:  repoverify.DefaultGitHubAPIBase,
	})
	t.Cleanup(func() { repoverify.SetCurrent(prev) })
}

// vfForge is a forge client that records the requested paths. A path with no
// configured result is unavailable. It never reaches the network.
type vfForge struct {
	mu      sync.Mutex
	paths   []string
	results map[string]repoverify.ForgeResult
}

func (f *vfForge) PublicCheck(_ context.Context, path string) repoverify.ForgeResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, path)
	if r, ok := f.results[path]; ok {
		return r
	}
	return repoverify.ForgeResult{Outcome: repoverify.ForgeUnavailable}
}

func (f *vfForge) requested() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

// vfUseForge installs a vfForge for one test.
func vfUseForge(t *testing.T, results map[string]repoverify.ForgeResult) *vfForge {
	t.Helper()
	f := &vfForge{results: results}
	t.Cleanup(repoverify.SetForgeForTest(f))
	return f
}

func vfPublic(id, owner, fullName string) repoverify.ForgeResult {
	return repoverify.ForgeResult{Outcome: repoverify.ForgePublic, FullName: fullName, Identity: &repoverify.ForgeIdentity{
		RepositoryID: id, OwnerID: owner, FullName: fullName, DefaultBranch: "main",
	}}
}

// vfNotCanonical is a public response whose full_name is not the requested
// path (a renamed repository).
func vfNotCanonical(id, owner, fullName string) repoverify.ForgeResult {
	r := vfPublic(id, owner, fullName)
	r.Outcome = repoverify.ForgeNotCanonical
	return r
}

// vfDao is an in-memory RepositoryDao with the semantics of the SQL DAO for
// the verification paths. It counts its writes.
type vfDao struct {
	mu      sync.Mutex
	repos   map[string]*Repository
	seq     int
	start   *time.Time
	last    time.Time
	writes  int
	deletes int
	// runtimes, imported, soleOwners, and registeredTrusts are the delete
	// impact of each Repository id (PLAT-DATA-46).
	runtimes         map[string][]NamedResource
	imported         map[string][]ImportedResource
	soleOwners       map[string][]SoleOwnerAccount
	registeredTrusts map[string]int64
	// impactErr, when set, fails DeleteImpactSummary.
	impactErr error
	// deleteLockErr, when set, fails LockForDelete.
	deleteLockErr error
	// locks records each import lock, as "delete:<id>" or "import:<id>".
	locks []string
	// getForUpdateHook runs at the start of GetForUpdate.
	getForUpdateHook func(id string)
}

func newVFDao() *vfDao {
	start := time.Now().UTC().Add(-24 * time.Hour)
	return &vfDao{repos: map[string]*Repository{}, start: &start}
}

func vfClone(r *Repository) *Repository {
	c := *r
	return &c
}

// tick returns a time after every earlier tick, so each write changes
// updated_at.
func (d *vfDao) tick() time.Time {
	now := time.Now().UTC()
	if !now.After(d.last) {
		now = d.last.Add(time.Microsecond)
	}
	d.last = now
	return now
}

// seed stores r as is (no write is counted) and returns a copy.
func (d *vfDao) seed(r *Repository) *Repository {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.ID == "" {
		d.seq++
		r.ID = fmt.Sprintf("seed-%03d", d.seq)
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = d.tick()
	}
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = r.CreatedAt
	}
	if r.Provider == "" {
		r.Provider = "github"
	}
	d.repos[r.ID] = vfClone(r)
	return vfClone(r)
}

// stored returns a copy of the stored Repository id, or nil.
func (d *vfDao) stored(id string) *Repository {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.repos[id]
	if !ok {
		return nil
	}
	return vfClone(r)
}

// mutate changes the stored Repository id in place (no write is counted).
func (d *vfDao) mutate(id string, f func(r *Repository)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f(d.repos[id])
}

func (d *vfDao) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.repos)
}

func (d *vfDao) writeCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.writes
}

func (d *vfDao) sortedIDs() []string {
	ids := make([]string, 0, len(d.repos))
	for id := range d.repos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// GetForUpdate is Get; getForUpdateHook, when set, runs first, so a test can
// change the Repository between the handler check and the locked read.
func (d *vfDao) GetForUpdate(ctx context.Context, id string) (*Repository, error) {
	if d.getForUpdateHook != nil {
		d.getForUpdateHook(id)
	}
	return d.Get(ctx, id)
}

func (d *vfDao) Get(_ context.Context, id string) (*Repository, error) {
	if r := d.stored(id); r != nil {
		return r, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (d *vfDao) Create(_ context.Context, r *Repository) (*Repository, error) {
	return d.seed(r), nil
}

func (d *vfDao) Replace(_ context.Context, r *Repository) (*Repository, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.writes++
	d.repos[r.ID] = vfClone(r)
	return vfClone(r), nil
}

func (d *vfDao) Delete(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deletes++
	d.writes++
	delete(d.repos, id)
	return nil
}

func (d *vfDao) FindByIDs(_ context.Context, ids []string) (RepositoryList, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := RepositoryList{}
	for _, id := range ids {
		if r, ok := d.repos[id]; ok {
			out = append(out, vfClone(r))
		}
	}
	return out, nil
}

func (d *vfDao) All(_ context.Context) (RepositoryList, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := RepositoryList{}
	for _, id := range d.sortedIDs() {
		out = append(out, vfClone(d.repos[id]))
	}
	return out, nil
}

func (d *vfDao) VisibleIDs(_ context.Context, username string) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ids := []string{}
	for _, id := range d.sortedIDs() {
		if visibleWithoutAdmin(username, d.repos[id]) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (d *vfDao) SecretSourceExists(_ context.Context, id string) (bool, error) {
	return id == "ss-1" || id == "ss-2", nil
}

func (d *vfDao) ReferencingAgentRuntimes(_ context.Context, id string) ([]NamedResource, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]NamedResource(nil), d.runtimes[id]...), nil
}

func (d *vfDao) ImportedResources(_ context.Context, id string) ([]ImportedResource, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]ImportedResource(nil), d.imported[id]...), nil
}

func (d *vfDao) SoleGatewayOwners(_ context.Context, id string) ([]SoleOwnerAccount, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]SoleOwnerAccount(nil), d.soleOwners[id]...), nil
}

func (d *vfDao) RegisteredCITrustCount(_ context.Context, id string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.registeredTrusts[id], nil
}

func (d *vfDao) DeleteImpactSummary(_ context.Context, id string) (*DeleteImpact, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.impactErr != nil {
		return nil, d.impactErr
	}
	return NewDeleteImpact(d.imported[id], d.runtimes[id], d.soleOwners[id], d.registeredTrusts[id]), nil
}

func (d *vfDao) LockForDelete(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deleteLockErr != nil {
		return d.deleteLockErr
	}
	d.locks = append(d.locks, "delete:"+id)
	return nil
}

func (d *vfDao) LockForImportWrite(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.locks = append(d.locks, "import:"+id)
	return nil
}

func (d *vfDao) CreateWithUniqueURL(_ context.Context, r *Repository) (*Repository, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var verified []*Repository
	for _, o := range d.repos {
		if o.VerificationState == repoverify.StateVerified {
			verified = append(verified, o)
		}
	}
	if verifiedConflict(r, verified) {
		return nil, ErrURLConflict
	}
	d.seq++
	r.ID = fmt.Sprintf("repo-%03d", d.seq)
	r.CreatedAt = d.tick()
	r.UpdatedAt = r.CreatedAt
	d.writes++
	d.repos[r.ID] = vfClone(r)
	return vfClone(r), nil
}

func (d *vfDao) updateColumn(id string, f func(r *Repository)) (*Repository, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.repos[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	f(r)
	r.UpdatedAt = d.tick()
	d.writes++
	return vfClone(r), nil
}

func (d *vfDao) UpdateSecretSource(_ context.Context, id, secretSourceID string) (*Repository, error) {
	return d.updateColumn(id, func(r *Repository) { r.SecretSourceId = secretSourceID })
}

func (d *vfDao) UpdateStatus(_ context.Context, id string, status *string) (*Repository, error) {
	return d.updateColumn(id, func(r *Repository) { r.Status = status })
}

func (d *vfDao) Registrations(context.Context) ([]repoverify.Registration, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []repoverify.Registration{}
	for _, id := range d.sortedIDs() {
		out = append(out, registrationOf(d.repos[id]))
	}
	return out, nil
}

func (d *vfDao) VerificationContext(context.Context) (repoverify.Context, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return repoverify.Context{Mode: repoverify.Current().Mode(), EnforcementStart: d.start, Now: time.Now().UTC()}, nil
}

func (d *vfDao) RequestVerification(_ context.Context, id string, now time.Time, interval time.Duration) (*Repository, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.repos[id]
	if !ok {
		return nil, false, gorm.ErrRecordNotFound
	}
	if r.VerificationRequestedAt != nil && r.VerificationRequestedAt.After(now.Add(-interval)) {
		return vfClone(r), false, nil
	}
	t := now
	r.VerificationRequestedAt = &t
	r.UpdatedAt = d.tick()
	d.writes++
	return vfClone(r), true, nil
}

func (d *vfDao) ApplyObservation(_ context.Context, id string, apply ObservationApply) (ObservationResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, ok := d.repos[id]
	if !ok {
		return ObservationResult{}, gorm.ErrRecordNotFound
	}
	var others []*Repository
	for _, oid := range d.sortedIDs() {
		if oid != id {
			others = append(others, vfClone(d.repos[oid]))
		}
	}
	next, err := apply(vfClone(cur), others)
	if err != nil {
		return ObservationResult{}, err
	}
	if next == nil {
		return ObservationResult{Repository: vfClone(cur)}, nil
	}
	out := ObservationResult{Changed: true}
	before := cur.VerificationState
	next.UpdatedAt = d.tick()
	d.repos[id] = vfClone(next)
	d.writes++
	if next.VerificationState == repoverify.StateVerified && before != repoverify.StateVerified {
		reg := registrationOf(next)
		for _, o := range others {
			if o.VerificationState != repoverify.StatePending || !repoverify.SameRepository(reg, registrationOf(o)) {
				continue
			}
			s := d.repos[o.ID]
			s.VerificationState, s.VerificationReason = repoverify.StateSuperseded, repoverify.ReasonSuperseded
			clearPullRequest(s)
			d.writes++
			out.Superseded = append(out.Superseded, o.ID)
		}
	}
	out.Repository = vfClone(d.repos[id])
	return out, nil
}

func (d *vfDao) ExpirePending(ctx context.Context, c repoverify.Context, emit func(context.Context, string) error) ([]string, error) {
	if c.Mode != repoverify.ModeEnforce {
		return nil, nil
	}
	d.mu.Lock()
	var candidates []string
	for _, id := range d.sortedIDs() {
		r := d.repos[id]
		if r.VerificationState != repoverify.StatePending || repoverify.EffectiveState(registrationOf(r), c) != repoverify.StateExpired {
			continue
		}
		candidates = append(candidates, id)
	}
	d.mu.Unlock()
	var expired []string
	var errs []error
	for _, id := range candidates {
		// The event commits with the state: a failed event leaves the row
		// Pending, and the other rows are still expired, as in the real DAO.
		if err := emit(ctx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		d.mu.Lock()
		r := d.repos[id]
		r.VerificationState, r.VerificationReason = repoverify.StateExpired, repoverify.ReasonExpired
		clearPullRequest(r)
		d.writes++
		d.mu.Unlock()
		expired = append(expired, id)
	}
	return expired, stderrors.Join(errs...)
}

func (d *vfDao) BackfillChallenges(context.Context, func(context.Context, string) error) ([]string, error) {
	return nil, nil
}

// vfEvents records the events of the service.
type vfEvents struct {
	mu     sync.Mutex
	events []api.Event
}

func (e *vfEvents) Create(_ context.Context, ev *api.Event) (*api.Event, *errors.ServiceError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, *ev)
	return ev, nil
}

func (e *vfEvents) Get(context.Context, string) (*api.Event, *errors.ServiceError) { return nil, nil }
func (e *vfEvents) Replace(_ context.Context, ev *api.Event) (*api.Event, *errors.ServiceError) {
	return ev, nil
}
func (e *vfEvents) Delete(context.Context, string) *errors.ServiceError       { return nil }
func (e *vfEvents) All(context.Context) (api.EventList, *errors.ServiceError) { return nil, nil }
func (e *vfEvents) FindByIDs(context.Context, []string) (api.EventList, *errors.ServiceError) {
	return nil, nil
}
func (e *vfEvents) FindUnreconciled(context.Context, time.Duration) (api.EventList, *errors.ServiceError) {
	return nil, nil
}

func (e *vfEvents) DeleteReconciledBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	return 0, nil
}

func (e *vfEvents) DeleteCreatedBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	return 0, nil
}
func (e *vfEvents) FindBySourceAndType(context.Context, string, api.EventType) (api.EventList, *errors.ServiceError) {
	return nil, nil
}

func (e *vfEvents) total() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.events)
}

// of counts the events of one type for one Repository.
func (e *vfEvents) of(id string, typ api.EventType) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, ev := range e.events {
		if ev.SourceID == id && ev.EventType == typ && ev.Source == repositoryEventSource {
			n++
		}
	}
	return n
}

var _ services.EventService = &vfEvents{}

// vfOwners is an owner check with a fixed set of valid owners.
type vfOwners struct {
	valid map[string]bool
	err   error
}

func (o vfOwners) ValidOwners(_ context.Context, usernames []string) ([]string, error) {
	if o.err != nil {
		return nil, o.err
	}
	out := []string{}
	for _, u := range usernames {
		if o.valid[u] {
			out = append(out, u)
		}
	}
	return out, nil
}

func vfValid(usernames ...string) vfOwners {
	m := map[string]bool{}
	for _, u := range usernames {
		m[u] = true
	}
	return vfOwners{valid: m}
}

// vfDirectory is a realm directory with a fixed set of users. It records the
// usernames it resolved.
type vfDirectory struct {
	mu       sync.Mutex
	users    map[string]bool
	err      error
	resolved []string
}

func (d *vfDirectory) Search(context.Context, string, int) ([]directory.User, error) {
	return nil, nil
}

func (d *vfDirectory) Resolve(_ context.Context, username string) (directory.User, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.resolved = append(d.resolved, username)
	if d.err != nil {
		return directory.User{}, false, d.err
	}
	if d.users[username] {
		return directory.User{Username: username}, true, nil
	}
	return directory.User{}, false, nil
}

func (d *vfDirectory) ResolveMany(ctx context.Context, usernames []string) ([]directory.User, error) {
	var out []directory.User
	for _, u := range usernames {
		user, found, err := d.Resolve(ctx, u)
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, user)
		}
	}
	return out, nil
}

// vfLookup is a role binding lookup keyed by user id.
type vfLookup map[string][]rbac.BindingSummary

func (l vfLookup) FindBindingsByUserID(_ context.Context, userID string) ([]rbac.BindingSummary, error) {
	return l[userID], nil
}

var (
	vfCreator = rbac.BindingSummary{RoleName: "gateway:creator", Scope: "global"}
	vfAdmin   = rbac.BindingSummary{RoleName: "platform:admin", Scope: "global"}
)

// vfStandardLookup: user-a, user-b, user-x, alice, and bob are
// gateway:creator; user-p is platform:admin; maint-1, maint-2, user-c, and
// bobby hold no role.
func vfStandardLookup() vfLookup {
	return vfLookup{
		"uid-user-a": {vfCreator},
		"uid-user-b": {vfCreator},
		"uid-user-x": {vfCreator},
		"uid-user-p": {vfAdmin},
		"uid-alice":  {vfCreator},
		"uid-bob":    {vfCreator},
	}
}

// vfCtx is the context of an authenticated caller: the JWT username and the
// RBAC user id "uid-<user>". An empty user is an anonymous context.
func vfCtx(user string) context.Context {
	ctx := context.Background()
	if user == "" {
		return ctx
	}
	ctx = context.WithValue(ctx, rbac.ContextUserIDKey, "uid-"+user)
	return context.WithValue(ctx, auth.ContextAuthKey, &jwt.Token{Claims: jwt.MapClaims{"username": user}})
}

// vfGeneric is the list service of the handler over a vfDao.
type vfGeneric struct {
	dao *vfDao
	// searches records the search of each list call.
	searches *[]string
}

func (g vfGeneric) List(ctx context.Context, _ string, args *services.ListArguments, resourceList interface{}) (*api.PagingMeta, *errors.ServiceError) {
	if g.searches != nil {
		*g.searches = append(*g.searches, args.Search)
	}
	all, _ := g.dao.All(ctx)
	allowed, restricted := vfVisibleIDsOf(args.Search)
	items := resourceList.(*[]Repository)
	for _, r := range all {
		if restricted && !allowed[r.ID] {
			continue
		}
		*items = append(*items, *r)
	}
	return &api.PagingMeta{Page: 1, Size: int64(len(*items)), Total: int64(len(*items))}, nil
}

// vfVisibleIDsRe matches the visibility clause that the handler appends to
// the search (visibleIDsFilter).
var vfVisibleIDsRe = regexp.MustCompile(`id in \(([^)]*)\)$`)

// vfVisibleIDsOf returns the ids of the visibility clause at the end of
// search, and whether there is one. The fake applies only that clause.
func vfVisibleIDsOf(search string) (map[string]bool, bool) {
	m := vfVisibleIDsRe.FindStringSubmatch(search)
	if m == nil {
		return nil, false
	}
	out := map[string]bool{}
	for _, part := range strings.Split(m[1], ",") {
		if id := strings.Trim(strings.TrimSpace(part), "'"); id != "" {
			out[id] = true
		}
	}
	return out, true
}

// vfFixture is a service and a handler over one vfDao.
type vfFixture struct {
	dao     *vfDao
	events  *vfEvents
	svc     RepositoryService
	handler *repositoryHandler
	// searches holds the search of each list call that reached the list
	// service.
	searches []string
}

func newVFFixture(owners ownerChecker) *vfFixture {
	dao := newVFDao()
	events := &vfEvents{}
	svc := NewRepositoryServiceWithOwners(dao, events, owners)
	f := &vfFixture{dao: dao, events: events, svc: svc}
	f.handler = NewRepositoryHandler(svc, vfGeneric{dao: dao, searches: &f.searches}, &accessResolver{bindings: vfStandardLookup()})
	return f
}

// do sends one REST request of op ("get", "list", "create", "patch",
// "verify", "delete") as user. For "list", body is the raw query string.
func (f *vfFixture) do(t *testing.T, op, user, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	method := map[string]string{
		"get": http.MethodGet, "list": http.MethodGet, "create": http.MethodPost,
		"patch": http.MethodPatch, "verify": http.MethodPost, "delete": http.MethodDelete,
	}[op]
	path := "/api/hypershell/ext/repositories"
	if id != "" {
		path += "/" + id
	}
	if op == "verify" {
		path += "/verify"
	}
	if op == "list" && body != "" {
		path += "?" + body
		body = ""
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(vfCtx(user))
	if id != "" {
		req = mux.SetURLVars(req, map[string]string{"id": id})
	}
	rec := httptest.NewRecorder()
	switch op {
	case "get":
		f.handler.Get(rec, req)
	case "list":
		f.handler.List(rec, req)
	case "create":
		f.handler.Create(rec, req)
	case "patch":
		f.handler.Patch(rec, req)
	case "verify":
		f.handler.Verify(rec, req)
	case "delete":
		f.handler.Delete(rec, req)
	default:
		t.Fatalf("unknown op %q", op)
	}
	return rec
}

// vfJSON decodes a JSON object response.
func vfJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not a JSON object (status %d)", rec.Code)
	}
	return out
}

// vfRepresentation decodes a Repository response.
func vfRepresentation(t *testing.T, rec *httptest.ResponseRecorder) openapi.Repository {
	t.Helper()
	var out openapi.Repository
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not a Repository (status %d): %v", rec.Code, err)
	}
	return out
}

// vfReason is the reason of an error response.
func vfReason(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	reason, _ := vfJSON(t, rec)["reason"].(string)
	return reason
}

// vfEntry is one entry of a registration file.
func vfEntry(instance, repositoryID, challenge string, owners ...string) string {
	return fmt.Sprintf("    - instance: %s\n      repository_id: %s\n      challenge: %s\n      owners: [%s]\n",
		instance, repositoryID, challenge, strings.Join(owners, ", "))
}

// vfFile is a registration file with the given entries.
func vfFile(entries ...string) []byte {
	return []byte("apiVersion: hypershell.redhat.io/v1\nkind: RepositoryRegistration\nspec:\n  registrations:\n" + strings.Join(entries, ""))
}

// vfFound is a FOUND observation on the branch main.
func vfFound(repositoryID, ownerID, fullName, sha string, file []byte) *Observation {
	return &Observation{
		Result: ResultFound, ForgeRepositoryID: repositoryID, ForgeOwnerID: ownerID,
		ForgeFullName: fullName, ForgeDefaultBranch: "main", CommitSha: sha, RegistrationFile: file,
		PullRequestSearch: PullRequestSearchSkipped,
	}
}

// vfChallenge returns a new registration challenge.
func vfChallenge(t *testing.T) string {
	t.Helper()
	c, err := repoverify.NewChallenge()
	if err != nil {
		t.Fatalf("new challenge: %v", err)
	}
	return c
}

// vfOwnersJSON is the stored owners column of usernames.
func vfOwnersJSON(usernames ...string) string {
	raw, _ := json.Marshal(usernames)
	return string(raw)
}

// vfPending seeds a Pending registration of url with a recorded forge
// identity (empty ids for none).
func (f *vfFixture) vfPending(t *testing.T, url, registrant, forgeID, ownerID string) *Repository {
	t.Helper()
	full := strings.TrimPrefix(url, "https://github.com/")
	r := &Repository{
		Name: full, Url: url, Provider: "github", Registrant: registrant,
		Challenge: vfChallenge(t), VerificationState: repoverify.StatePending,
		VerificationReason: repoverify.ReasonAwaitingProof,
		ForgeRepositoryID:  forgeID, ForgeOwnerID: ownerID,
	}
	if forgeID != "" {
		r.ForgeFullName, r.ForgeDefaultBranch = full, "main"
	}
	return f.dao.seed(r)
}

// vfVerified seeds a Verified registration of url with owners.
func (f *vfFixture) vfVerified(t *testing.T, url, registrant, forgeID, ownerID string, owners ...string) *Repository {
	t.Helper()
	full := strings.TrimPrefix(url, "https://github.com/")
	verifiedAt := time.Now().UTC().Add(-time.Hour)
	return f.dao.seed(&Repository{
		Name: full, Url: url, Provider: "github", Registrant: registrant,
		Owners: vfOwnersJSON(owners...), Challenge: vfChallenge(t),
		VerificationState: repoverify.StateVerified, VerificationReason: repoverify.ReasonVerified,
		ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID, ForgeFullName: full, ForgeDefaultBranch: "main",
		VerifiedAt: &verifiedAt, VerifiedCommitSha: vfShaC1,
	})
}

// status returns the computed status of id.
func (f *vfFixture) status(t *testing.T, id string) repoverify.Status {
	t.Helper()
	statuses, _, svcErr := f.svc.Statuses(context.Background())
	if svcErr != nil {
		t.Fatalf("statuses: %s", svcErr.Reason)
	}
	st, ok := statuses[id]
	if !ok {
		t.Fatalf("no computed status for %s", id)
	}
	return st
}

// sameStored reports whether two stored registrations have the same
// verification fields and updated_at.
func vfSameStored(a, b *Repository) bool {
	return sameVerification(a, b) && a.UpdatedAt.Equal(b.UpdatedAt) && a.Challenge == b.Challenge &&
		timeEqual(a.VerificationRequestedAt, b.VerificationRequestedAt) && a.SecretSourceId == b.SecretSourceId
}

// vfCandidate is a valid pull request candidate with file at its head commit.
func vfCandidate(number int64, title, author string, file []byte) PullRequestCandidate {
	return PullRequestCandidate{
		Number: number, Title: title, Author: author,
		HeadCommitSha: strings.Repeat("d", 40), RegistrationFile: file,
	}
}
