package repositories_test

// Integration tests of repository verification over the SQL DAO and the
// PostgreSQL test database (PLAT-DATA-38, PLAT-DATA-42, PLAT-DATA-44). Every
// name starts with "iv" to stay apart from the other tests of the package.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	trexdb "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

const ivInstance = "https://hypershell.example.com"

// ivSettings sets the process-global verification settings for one test.
func ivSettings(t *testing.T, mode repoverify.Mode, instanceURL string) {
	t.Helper()
	prev := repoverify.Current()
	repoverify.SetCurrent(repoverify.Settings{
		ConfiguredMode: mode, InstanceURL: instanceURL, GitHubAPIBase: repoverify.DefaultGitHubAPIBase,
	})
	t.Cleanup(func() { repoverify.SetCurrent(prev) })
}

// ivNoForge is a forge that is never reachable, so no test reaches the
// internet.
type ivNoForge struct{}

func (ivNoForge) PublicCheck(context.Context, string) repoverify.ForgeResult {
	return repoverify.ForgeResult{Outcome: repoverify.ForgeUnavailable}
}

// ivStart prepares the database for one test: a reset database, no cached
// enforcement start, and no forge.
func ivStart(t *testing.T) (context.Context, *test.Helper, *openapi.APIClient) {
	t.Helper()
	h, client := test.RegisterIntegration(t)
	repoverify.ResetEnforcementStartCacheForTest()
	t.Cleanup(repoverify.ResetEnforcementStartCacheForTest)
	t.Cleanup(func() {
		// Leave no enforcement start for the tests that follow.
		if err := ivDB(context.Background()).Exec("DELETE FROM " + repoverify.SettingsTable).Error; err != nil {
			t.Errorf("clear the enforcement start: %v", err)
		}
	})
	t.Cleanup(repoverify.SetForgeForTest(ivNoForge{}))
	return context.Background(), h, client
}

func ivDB(ctx context.Context) *gorm.DB {
	return environments.Environment().Database.SessionFactory.New(ctx)
}

func ivSessions() repoverify.Sessions {
	return environments.Environment().Database.SessionFactory
}

func ivDao() repositories.RepositoryDao {
	return repositories.NewRepositoryDao(&environments.Environment().Database.SessionFactory)
}

// ivEvents records the events of the service.
type ivEvents struct {
	mu     sync.Mutex
	events []api.Event
}

func (e *ivEvents) Create(_ context.Context, ev *api.Event) (*api.Event, *errors.ServiceError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, *ev)
	return ev, nil
}
func (e *ivEvents) Get(context.Context, string) (*api.Event, *errors.ServiceError) { return nil, nil }
func (e *ivEvents) Replace(_ context.Context, ev *api.Event) (*api.Event, *errors.ServiceError) {
	return ev, nil
}
func (e *ivEvents) Delete(context.Context, string) *errors.ServiceError       { return nil }
func (e *ivEvents) All(context.Context) (api.EventList, *errors.ServiceError) { return nil, nil }
func (e *ivEvents) FindByIDs(context.Context, []string) (api.EventList, *errors.ServiceError) {
	return nil, nil
}
func (e *ivEvents) FindUnreconciled(context.Context, time.Duration) (api.EventList, *errors.ServiceError) {
	return nil, nil
}
func (e *ivEvents) FindBySourceAndType(context.Context, string, api.EventType) (api.EventList, *errors.ServiceError) {
	return nil, nil
}

func (e *ivEvents) total() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.events)
}

func (e *ivEvents) of(id string, typ api.EventType) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, ev := range e.events {
		if ev.SourceID == id && ev.EventType == typ {
			n++
		}
	}
	return n
}

var _ services.EventService = &ivEvents{}

// ivOwners accepts every owner.
type ivOwners struct{}

func (ivOwners) ValidOwners(_ context.Context, usernames []string) ([]string, error) {
	return append([]string{}, usernames...), nil
}

var ivSeq atomic.Int64

// ivForgeID is a forge id that no other test uses.
func ivForgeID() string {
	return fmt.Sprintf("%d%d", time.Now().UnixNano()%1_000_000_000, ivSeq.Add(1))
}

// ivOwner is a GitHub owner that no other test uses.
func ivOwner() string {
	return "acme-" + strings.ToLower(api.NewID())[:10]
}

func ivChallenge(t *testing.T) string {
	t.Helper()
	c, err := repoverify.NewChallenge()
	if err != nil {
		t.Fatalf("new challenge: %v", err)
	}
	return c
}

// ivSeed stores r as given through the SQL DAO.
func ivSeed(t *testing.T, ctx context.Context, r *repositories.Repository) *repositories.Repository {
	t.Helper()
	if r.Provider == "" {
		r.Provider = "github"
	}
	if r.Name == "" {
		r.Name = strings.TrimPrefix(r.Url, "https://github.com/")
	}
	if r.Challenge == "" {
		r.Challenge = ivChallenge(t)
	}
	created, err := ivDao().Create(ctx, r)
	if err != nil {
		t.Fatalf("seed repository: %v", err)
	}
	return created
}

// ivPending stores a Pending registration of url with a recorded identity.
func ivPending(t *testing.T, ctx context.Context, url, registrant, forgeID, ownerID string) *repositories.Repository {
	t.Helper()
	full := strings.TrimPrefix(url, "https://github.com/")
	return ivSeed(t, ctx, &repositories.Repository{
		Url: url, Registrant: registrant,
		VerificationState: repoverify.StatePending, VerificationReason: repoverify.ReasonAwaitingProof,
		ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID, ForgeFullName: full, ForgeDefaultBranch: "main",
	})
}

func ivOwnersJSON(usernames ...string) string {
	raw, _ := json.Marshal(usernames)
	return string(raw)
}

// ivFile is a registration file with one entry.
func ivFile(repositoryID, challenge string, owners ...string) []byte {
	return []byte(fmt.Sprintf("apiVersion: hypershell.redhat.io/v1\nkind: RepositoryRegistration\nspec:\n  registrations:\n"+
		"    - instance: %s\n      repository_id: %s\n      challenge: %s\n      owners: [%s]\n",
		ivInstance, repositoryID, challenge, strings.Join(owners, ", ")))
}

func ivFound(forgeID, ownerID, fullName string, file []byte) *repositories.Observation {
	return &repositories.Observation{
		Result: repositories.ResultFound, ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID,
		ForgeFullName: fullName, ForgeDefaultBranch: "main", CommitSha: strings.Repeat("c", 40), RegistrationFile: file,
	}
}

func ivGet(t *testing.T, ctx context.Context, id string) *repositories.Repository {
	t.Helper()
	r, err := ivDao().Get(ctx, id)
	if err != nil {
		t.Fatalf("get %s: %v", id, err)
	}
	return r
}

// ivSetStart stores the enforcement start and forgets the cached one.
func ivSetStart(t *testing.T, ctx context.Context, start time.Time) {
	t.Helper()
	if err := ivDB(ctx).Exec("INSERT INTO "+repoverify.SettingsTable+" (id, enforcement_start) VALUES ('singleton', ?) "+
		"ON CONFLICT (id) DO UPDATE SET enforcement_start = EXCLUDED.enforcement_start", start).Error; err != nil {
		t.Fatalf("store the enforcement start: %v", err)
	}
	repoverify.ResetEnforcementStartCacheForTest()
}

// ---------------------------------------------------------------------------
// PLAT-DATA-38
// ---------------------------------------------------------------------------

// A matching report for the maintainers' R2 makes R2 Verified and the
// squatter's Pending R1 Superseded, in the transaction of the report.
// Verifies: PLAT-DATA-38.03
func TestVerificationIntegrationSquatterSuperseded(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	owner := ivOwner()
	url := "https://github.com/" + owner + "/app"
	forgeID, ownerID := ivForgeID(), ivForgeID()
	r1 := ivPending(t, ctx, url, "user-x", forgeID, ownerID)
	r2 := ivPending(t, ctx, url, "user-a", forgeID, ownerID)
	events := &ivEvents{}
	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), events, ivOwners{})

	got, err := svc.ReportObservation(ctx, r2.ID, ivFound(forgeID, ownerID, owner+"/app", ivFile(forgeID, r2.Challenge, "maint-1")))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("R2 state = %s, want Verified", got.VerificationState)
	}
	stored1 := ivGet(t, ctx, r1.ID)
	if stored1.VerificationState != repoverify.StateSuperseded || stored1.VerificationReason != repoverify.ReasonSuperseded {
		t.Fatalf("R1 state/reason = %s/%s, want Superseded/Superseded", stored1.VerificationState, stored1.VerificationReason)
	}
	// R1 is Superseded as soon as the report returns, with no other call in
	// between, and the report emits one update event for each.
	if events.of(r2.ID, api.UpdateEventType) != 1 || events.of(r1.ID, api.UpdateEventType) != 1 {
		t.Fatalf("update events R2/R1 = %d/%d, want 1/1", events.of(r2.ID, api.UpdateEventType), events.of(r1.ID, api.UpdateEventType))
	}
}

// A matching report for the Unverified R0 while R2 of the same repository is
// Verified keeps R0 Unverified with RepositoryAlreadyVerified; only R2 is
// Verified.
// Verifies: PLAT-DATA-38.04
func TestVerificationIntegrationSecondRegistrationCannotVerify(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	owner := ivOwner()
	url := "https://github.com/" + owner + "/app"
	forgeID, ownerID := ivForgeID(), ivForgeID()
	verifiedAt := time.Now().UTC().Add(-time.Hour)
	r2 := ivSeed(t, ctx, &repositories.Repository{
		Url: url, Registrant: "user-a", Owners: ivOwnersJSON("maint-1"),
		VerificationState: repoverify.StateVerified, VerificationReason: repoverify.ReasonVerified,
		ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID, ForgeFullName: owner + "/app", ForgeDefaultBranch: "main",
		VerifiedAt: &verifiedAt, VerifiedCommitSha: strings.Repeat("a", 40),
	})
	r0 := ivSeed(t, ctx, &repositories.Repository{
		Url: url, Registrant: "user-b", Owners: ivOwnersJSON("maint-9"),
		VerificationState: repoverify.StateUnverified, VerificationReason: repoverify.ReasonRegistrationEntryMismatch,
		ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID, ForgeFullName: owner + "/app", ForgeDefaultBranch: "main",
	})
	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), &ivEvents{}, ivOwners{})

	got, err := svc.ReportObservation(ctx, r0.ID, ivFound(forgeID, ownerID, owner+"/app", ivFile(forgeID, r0.Challenge, "maint-9")))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateUnverified || got.VerificationReason != repoverify.ReasonRepositoryAlreadyVerified {
		t.Fatalf("R0 state/reason = %s/%s, want Unverified/RepositoryAlreadyVerified", got.VerificationState, got.VerificationReason)
	}
	var verified []string
	if err := ivDB(ctx).Table("repositories").Where("deleted_at IS NULL AND url = ? AND verification_state = ?",
		url, repoverify.StateVerified).Pluck("id", &verified).Error; err != nil {
		t.Fatalf("list verified: %v", err)
	}
	if len(verified) != 1 || verified[0] != r2.ID {
		t.Fatalf("Verified registrations = %v, want only R2 %s", verified, r2.ID)
	}
}

// In enforce, a Pending registration past its pending_expires_at reads as
// Expired over REST; the expiry sweep stores Expired with one update event;
// a later report is refused and changes nothing.
// Verifies: PLAT-DATA-38.05
func TestVerificationIntegrationPendingExpires(t *testing.T) {
	ctx, h, client := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	ivSetStart(t, ctx, time.Now().UTC().Add(-30*24*time.Hour))
	owner := ivOwner()
	forgeID, ownerID := ivForgeID(), ivForgeID()
	r1 := ivSeed(t, ctx, &repositories.Repository{
		Meta: api.Meta{CreatedAt: time.Now().UTC().Add(-20 * 24 * time.Hour)},
		Url:  "https://github.com/" + owner + "/app", Registrant: "user-a",
		VerificationState: repoverify.StatePending, VerificationReason: repoverify.ReasonAwaitingProof,
		ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID, ForgeFullName: owner + "/app", ForgeDefaultBranch: "main",
	})

	read, _, err := client.DefaultAPI.GetRepository(h.NewAuthenticatedContext(h.NewRandAccount()), r1.ID).Execute()
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if read.GetVerificationState() != repoverify.StateExpired {
		t.Fatalf("read state = %s, want Expired", read.GetVerificationState())
	}
	if stored := ivGet(t, ctx, r1.ID); stored.VerificationState != repoverify.StatePending {
		t.Fatalf("a read changed the stored state to %s", stored.VerificationState)
	}

	events := &ivEvents{}
	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), events, ivOwners{})
	if err := svc.ExpirePending(ctx); err != nil {
		t.Fatalf("expire: %v", err)
	}
	stored := ivGet(t, ctx, r1.ID)
	if stored.VerificationState != repoverify.StateExpired || stored.VerificationReason != repoverify.ReasonExpired {
		t.Fatalf("stored state/reason = %s/%s, want Expired/Expired", stored.VerificationState, stored.VerificationReason)
	}
	if n := events.of(r1.ID, api.UpdateEventType); n != 1 || events.total() != 1 {
		t.Fatalf("events = %d (update of R1 %d), want one", events.total(), n)
	}
	// A second sweep finds nothing to do.
	if err := svc.ExpirePending(ctx); err != nil || events.total() != 1 {
		t.Fatalf("second sweep: err %v, events %d, want no new event", err, events.total())
	}

	_, err = svc.ReportObservation(ctx, r1.ID, ivFound(forgeID, ownerID, owner+"/app", ivFile(forgeID, r1.Challenge, "maint-1")))
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("report = %s, want FailedPrecondition", status.Code(err))
	}
	after := ivGet(t, ctx, r1.ID)
	if after.VerificationState != repoverify.StateExpired || after.Owners != stored.Owners || !after.UpdatedAt.Equal(stored.UpdatedAt) || events.total() != 1 {
		t.Fatal("a refused report changed R1 or emitted an event")
	}
}

// ivFailingEvents refuses every event.
type ivFailingEvents struct{ ivEvents }

func (e *ivFailingEvents) Create(context.Context, *api.Event) (*api.Event, *errors.ServiceError) {
	return nil, errors.GeneralError("the event store is unavailable")
}

// When the update event of an expiry cannot be written, the stored state stays
// Pending, and the next sweep stores Expired with one event. A refused report
// that finds R2 past its expiry stores Expired for it, even though the report
// itself changes nothing.
// Verifies: PLAT-DATA-38.09, PLAT-DATA-38.05
func TestVerificationIntegrationExpiryEventFailureRetried(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	ivSetStart(t, ctx, time.Now().UTC().Add(-30*24*time.Hour))
	seed := func() *repositories.Repository {
		owner := ivOwner()
		forgeID, ownerID := ivForgeID(), ivForgeID()
		return ivSeed(t, ctx, &repositories.Repository{
			Meta: api.Meta{CreatedAt: time.Now().UTC().Add(-20 * 24 * time.Hour)},
			Url:  "https://github.com/" + owner + "/app", Registrant: "user-a",
			VerificationState: repoverify.StatePending, VerificationReason: repoverify.ReasonAwaitingProof,
			ForgeRepositoryID: forgeID, ForgeOwnerID: ownerID, ForgeFullName: owner + "/app", ForgeDefaultBranch: "main",
		})
	}
	r1 := seed()

	failing := repositories.NewRepositoryServiceWithOwners(ivDao(), &ivFailingEvents{}, ivOwners{})
	if err := failing.ExpirePending(ctx); err == nil {
		t.Fatal("a sweep whose event failed reported no error")
	}
	if stored := ivGet(t, ctx, r1.ID); stored.VerificationState != repoverify.StatePending {
		t.Fatalf("stored state after a failed event = %s, want Pending", stored.VerificationState)
	}

	events := &ivEvents{}
	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), events, ivOwners{})
	if err := svc.ExpirePending(ctx); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if stored := ivGet(t, ctx, r1.ID); stored.VerificationState != repoverify.StateExpired {
		t.Fatalf("stored state after the next sweep = %s, want Expired", stored.VerificationState)
	}
	if n := events.of(r1.ID, api.UpdateEventType); n != 1 {
		t.Fatalf("update events of R1 = %d, want one", n)
	}

	// The report runs in a request transaction that rolls back on its error;
	// the Expired write that it triggers commits on its own.
	r2 := seed()
	reqCtx, err := trexdb.NewContext(ctx, environments.Environment().Database.SessionFactory)
	if err != nil {
		t.Fatalf("open the request transaction: %v", err)
	}
	_, err = svc.ReportObservation(reqCtx, r2.ID, ivFound(r2.ForgeRepositoryID, r2.ForgeOwnerID, r2.ForgeFullName,
		ivFile(r2.ForgeRepositoryID, r2.Challenge, "maint-1")))
	trexdb.MarkForRollback(reqCtx, err)
	trexdb.Resolve(reqCtx)
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("report = %s, want FailedPrecondition", status.Code(err))
	}
	if stored := ivGet(t, ctx, r2.ID); stored.VerificationState != repoverify.StateExpired {
		t.Fatalf("stored state of R2 after a refused report = %s, want Expired", stored.VerificationState)
	}
	if n := events.of(r2.ID, api.UpdateEventType); n != 1 {
		t.Fatalf("update events of R2 = %d, want one", n)
	}
}

// A Repository that an API server from before the migration writes during a
// rolling upgrade (it sets none of the verification columns) is Pending by the
// column defaults; the background pass gives it its own challenge, and in
// observe it is the import holder with import_source legacy.
// Verifies: PLAT-DATT-01.04
func TestVerificationIntegrationRollingUpgradeRowGetsChallenge(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeObserve, ivInstance)
	id := api.NewID()
	url := "https://github.com/" + ivOwner() + "/app"
	if err := ivDB(ctx).Exec(`INSERT INTO repositories (id, created_at, updated_at, name, url, provider, secret_source_id)
		VALUES (?, now(), now(), 'app', ?, 'github', '')`, id, url).Error; err != nil {
		t.Fatalf("insert an old-style row: %v", err)
	}
	if stored := ivGet(t, ctx, id); stored.VerificationState != repoverify.StatePending ||
		stored.VerificationReason != repoverify.ReasonAwaitingProof || stored.Challenge != "" {
		t.Fatalf("old-style row = %s/%s challenge %q, want Pending/AwaitingProof with no challenge",
			stored.VerificationState, stored.VerificationReason, stored.Challenge)
	}

	events := &ivEvents{}
	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), events, ivOwners{})
	if err := svc.BackfillChallenges(ctx); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	stored := ivGet(t, ctx, id)
	if stored.Challenge == "" || stored.VerificationState != repoverify.StatePending {
		t.Fatalf("after the backfill: state %s, challenge set %t", stored.VerificationState, stored.Challenge != "")
	}
	// The backfill emits the update event of the row, so watchers see it.
	if n := events.of(id, api.UpdateEventType); n != 1 {
		t.Fatalf("backfill events for the row = %d, want 1", n)
	}
	// A second pass changes nothing and emits nothing.
	if err := svc.BackfillChallenges(ctx); err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	if again := ivGet(t, ctx, id); again.Challenge != stored.Challenge {
		t.Fatal("a second backfill changed the challenge")
	}
	if n := events.of(id, api.UpdateEventType); n != 1 {
		t.Fatalf("events for the row after the second backfill = %d, want 1", n)
	}
	st, found, err := repoverify.StatusOf(ctx, ivDB(ctx), ivSessions(), id)
	if err != nil || !found {
		t.Fatalf("status: found %t, err %v", found, err)
	}
	if !st.ImportHolder || st.ImportSource != repoverify.ImportLegacy {
		t.Fatalf("import_source = %q, holder %t, want the legacy holder", st.ImportSource, st.ImportHolder)
	}
}

// ---------------------------------------------------------------------------
// PLAT-DATA-42
// ---------------------------------------------------------------------------

// ivProvider returns a live github CIProvider, creating one when there is
// none.
func ivProvider(t *testing.T, ctx context.Context) string {
	t.Helper()
	var existing []ciProviders.CIProvider
	if err := ivDB(ctx).Where("forge = ? AND deleted_at IS NULL", "github").Find(&existing).Error; err != nil {
		t.Fatalf("find provider: %v", err)
	}
	if len(existing) > 0 {
		return existing[0].ID
	}
	suffix := strings.ToLower(api.NewID())
	p := &ciProviders.CIProvider{
		Name: "github-" + suffix, Forge: "github", Issuer: "https://token.example.com/" + suffix,
		JwksUrl: "https://token.example.com/" + suffix + "/jwks", Audience: "hypershell",
	}
	p.ID = api.NewID()
	if err := ivDB(ctx).Create(p).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}
	return p.ID
}

// ivTrust stores a CITrust for subject repository subject with the given
// registered_repository_id, bypassing the service (a trust stored before
// the rule, or written in observe).
func ivTrust(t *testing.T, ctx context.Context, providerID, subject, registered string) string {
	t.Helper()
	tr := &ciTrusts.CITrust{
		Name: "trust-" + strings.ToLower(api.NewID()), CIProviderID: providerID, GatewayID: "gw-" + strings.ToLower(api.NewID()),
		SubjectRepository: &subject, Role: "gateway:user", RegisteredRepositoryID: registered,
	}
	tr.ID = api.NewID()
	if err := ivDB(ctx).Create(tr).Error; err != nil {
		t.Fatalf("create trust: %v", err)
	}
	return tr.ID
}

// A trust of acme/app with no registered_repository_id is linked to R1 when
// R1 verifies, and then reads verified with an empty enforce_would_block.
// Verifies: PLAT-DATA-42.08
func TestVerificationIntegrationTrustLinkedOnVerify(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	owner := ivOwner()
	url := "https://github.com/" + owner + "/app"
	trustID := ivTrust(t, ctx, ivProvider(t, ctx), owner+"/app", "")
	forgeID, ownerID := ivForgeID(), ivForgeID()
	r1 := ivPending(t, ctx, url, "user-a", forgeID, ownerID)

	trusts := ciTrusts.Service(&environments.Environment().Services)
	before, svcErr := trusts.Get(ctx, trustID)
	if svcErr != nil {
		t.Fatalf("get trust: %s", svcErr.Reason)
	}
	if before.RegisteredRepositoryID != "" || before.RepositoryRegistration != ciTrusts.RegistrationNotRegistered {
		t.Fatalf("precondition: trust registration = %s, want not registered", before.RepositoryRegistration)
	}

	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), &ivEvents{}, ivOwners{})
	got, err := svc.ReportObservation(ctx, r1.ID, ivFound(forgeID, ownerID, owner+"/app", ivFile(forgeID, r1.Challenge, "maint-1")))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("R1 state = %s, want Verified", got.VerificationState)
	}
	after, svcErr := trusts.Get(ctx, trustID)
	if svcErr != nil {
		t.Fatalf("get trust: %s", svcErr.Reason)
	}
	if after.RegisteredRepositoryID != r1.ID {
		t.Fatalf("registered_repository_id = %q, want R1 %s", after.RegisteredRepositoryID, r1.ID)
	}
	if after.RepositoryRegistration != ciTrusts.RegistrationVerified {
		t.Fatalf("repository_registration = %s, want verified", after.RepositoryRegistration)
	}
	if after.EnforceWouldBlock == nil || len(after.EnforceWouldBlock) != 0 {
		t.Fatalf("enforce_would_block = %v, want an empty list", after.EnforceWouldBlock)
	}
}

// A trust whose registered_repository_id names the deleted R0 keeps R0 when
// R2 of the same repository verifies, and reads repository_not_registered.
// Verifies: PLAT-DATA-42.09
func TestVerificationIntegrationLinkedTrustNotRelinked(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	owner := ivOwner()
	url := "https://github.com/" + owner + "/app"
	forgeID, ownerID := ivForgeID(), ivForgeID()
	r0 := ivPending(t, ctx, url, "user-a", forgeID, ownerID)
	if err := ivDao().Delete(ctx, r0.ID); err != nil {
		t.Fatalf("delete R0: %v", err)
	}
	trustID := ivTrust(t, ctx, ivProvider(t, ctx), owner+"/app", r0.ID)
	r2 := ivPending(t, ctx, url, "user-a", forgeID, ownerID)

	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), &ivEvents{}, ivOwners{})
	got, err := svc.ReportObservation(ctx, r2.ID, ivFound(forgeID, ownerID, owner+"/app", ivFile(forgeID, r2.Challenge, "maint-1")))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("R2 state = %s, want Verified", got.VerificationState)
	}
	trust, svcErr := ciTrusts.Service(&environments.Environment().Services).Get(ctx, trustID)
	if svcErr != nil {
		t.Fatalf("get trust: %s", svcErr.Reason)
	}
	if trust.RegisteredRepositoryID != r0.ID {
		t.Fatalf("registered_repository_id = %q, want R0 %s", trust.RegisteredRepositoryID, r0.ID)
	}
	if trust.RepositoryRegistration != ciTrusts.RegistrationNotRegistered {
		t.Fatalf("repository_registration = %s, want repository_not_registered", trust.RepositoryRegistration)
	}
}

// ---------------------------------------------------------------------------
// PLAT-DATA-44
// ---------------------------------------------------------------------------

// The enforcement start is stored once: replicas that start at the same time,
// a restart, and a return to enforce after observe all keep the first value;
// each Repository reads verification_mode enforce while the instance runs in
// enforce. (Each replica start is a call with no cached start.)
// Verifies: PLAT-DATA-44.02
func TestVerificationIntegrationEnforcementStartStoredOnce(t *testing.T) {
	ctx, h, client := ivStart(t)
	if err := ivDB(ctx).Exec("DELETE FROM " + repoverify.SettingsTable).Error; err != nil {
		t.Fatalf("clear the enforcement start: %v", err)
	}
	owner := ivOwner()
	r1 := ivPending(t, ctx, "https://github.com/"+owner+"/app", "user-a", ivForgeID(), ivForgeID())

	// The instance has run only in observe: no start is stored.
	ivSettings(t, repoverify.ModeObserve, ivInstance)
	if _, err := repoverify.LoadContext(ctx, ivDB(ctx), ivSessions()); err != nil {
		t.Fatalf("observe context: %v", err)
	}
	if start, err := repoverify.LoadEnforcementStart(ctx, ivDB(ctx)); err != nil || start != nil {
		t.Fatalf("observe stored an enforcement start (err %v)", err)
	}

	// T1: two replicas start in enforce at the same time.
	repoverify.SetCurrent(repoverify.Settings{ConfiguredMode: repoverify.ModeEnforce, InstanceURL: ivInstance, GitHubAPIBase: repoverify.DefaultGitHubAPIBase})
	var wg sync.WaitGroup
	starts := make([]time.Time, 2)
	errs := make([]error, 2)
	for i := range starts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			repoverify.ResetEnforcementStartCacheForTest()
			starts[i], errs[i] = repoverify.EnsureEnforcementStart(ctx, ivSessions())
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("replica %d: %v", i, err)
		}
	}
	t1 := starts[0]
	if !starts[1].Equal(t1) {
		t.Fatalf("replica starts differ: %s and %s", starts[0], starts[1])
	}

	readMode := func() string {
		got, _, err := client.DefaultAPI.GetRepository(h.NewAuthenticatedContext(h.NewRandAccount()), r1.ID).Execute()
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		return got.GetVerificationMode()
	}
	if m := readMode(); m != string(repoverify.ModeEnforce) {
		t.Fatalf("verification_mode = %s in enforce, want enforce", m)
	}

	// T2: one replica restarts.
	time.Sleep(10 * time.Millisecond)
	repoverify.ResetEnforcementStartCacheForTest()
	if t2, err := repoverify.EnsureEnforcementStart(ctx, ivSessions()); err != nil || !t2.Equal(t1) {
		t.Fatalf("after a restart the start is %s (err %v), want T1 %s", t2, err, t1)
	}

	// Observe, then enforce again at T3.
	repoverify.SetCurrent(repoverify.Settings{ConfiguredMode: repoverify.ModeObserve, InstanceURL: ivInstance, GitHubAPIBase: repoverify.DefaultGitHubAPIBase})
	repoverify.ResetEnforcementStartCacheForTest()
	if c, err := repoverify.LoadContext(ctx, ivDB(ctx), ivSessions()); err != nil || c.EnforcementStart == nil || !c.EnforcementStart.Equal(t1) {
		t.Fatalf("observe keeps the start: err %v", err)
	}
	if m := readMode(); m != string(repoverify.ModeObserve) {
		t.Fatalf("verification_mode = %s in observe, want observe", m)
	}
	time.Sleep(10 * time.Millisecond)
	repoverify.SetCurrent(repoverify.Settings{ConfiguredMode: repoverify.ModeEnforce, InstanceURL: ivInstance, GitHubAPIBase: repoverify.DefaultGitHubAPIBase})
	repoverify.ResetEnforcementStartCacheForTest()
	if t3, err := repoverify.EnsureEnforcementStart(ctx, ivSessions()); err != nil || !t3.Equal(t1) {
		t.Fatalf("after enforce again the start is %s (err %v), want T1 %s", t3, err, t1)
	}
	if m := readMode(); m != string(repoverify.ModeEnforce) {
		t.Fatalf("verification_mode = %s in enforce again, want enforce", m)
	}
}

// A request that stores the enforcement start and then rolls back keeps the
// start: it is stored on a detached session, so the value this replica caches
// is the committed one and every replica reads the same start.
// Verifies: PLAT-DATA-44.02
func TestVerificationIntegrationEnforcementStartSurvivesRolledBackRequest(t *testing.T) {
	ctx, _, _ := ivStart(t)
	if err := ivDB(ctx).Exec("DELETE FROM " + repoverify.SettingsTable).Error; err != nil {
		t.Fatalf("clear the enforcement start: %v", err)
	}
	repoverify.ResetEnforcementStartCacheForTest()
	t.Cleanup(repoverify.ResetEnforcementStartCacheForTest)
	repoverify.SetCurrent(repoverify.Settings{ConfiguredMode: repoverify.ModeEnforce, InstanceURL: ivInstance, GitHubAPIBase: repoverify.DefaultGitHubAPIBase})

	sf := environments.Environment().Database.SessionFactory
	txCtx, err := trexdb.NewContext(ctx, sf)
	if err != nil {
		t.Fatalf("open the request transaction: %v", err)
	}
	c, err := repoverify.LoadContext(txCtx, sf.New(txCtx), sf)
	if err != nil {
		t.Fatalf("enforce context: %v", err)
	}
	if c.EnforcementStart == nil {
		t.Fatal("enforce context has no enforcement start")
	}
	trexdb.MarkForRollback(txCtx, fmt.Errorf("the request failed"))
	if err := trexdb.ResolveErr(txCtx); err != nil {
		t.Fatalf("roll back the request: %v", err)
	}

	// Another replica, with no cached start, reads the stored row.
	repoverify.ResetEnforcementStartCacheForTest()
	stored, err := repoverify.LoadEnforcementStart(ctx, ivDB(ctx))
	if err != nil {
		t.Fatalf("read the enforcement start: %v", err)
	}
	if stored == nil {
		t.Fatal("the rolled-back request discarded the enforcement start")
	}
	if !stored.Equal(*c.EnforcementStart) {
		t.Fatalf("stored start %s, the request used %s", stored, c.EnforcementStart)
	}
}

// The migration sets a registration that existed before it to Pending with
// AwaitingProof, its own challenge, no registrant, no owners, and no forge
// identity, changes no other table (so an imported Gateway is unchanged), and
// in observe the registration keeps importing with import_source legacy.
// The test runs the migration in a transaction that it rolls back.
// Verifies: PLAT-DATT-01.01
func TestVerificationIntegrationMigrationBackfillsExistingRegistration(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeObserve, ivInstance)
	owner := ivOwner()
	r1 := ivPending(t, ctx, "https://github.com/"+owner+"/hypershell", "user-a", ivForgeID(), ivForgeID())

	tx := ivDB(ctx).Begin()
	if tx.Error != nil {
		t.Fatalf("begin: %v", tx.Error)
	}
	defer tx.Rollback()

	// The state before the migration: the verification columns do not exist.
	m := repositories.VerificationMigrationForTest()
	if err := m.Rollback(tx); err != nil {
		t.Fatalf("remove the verification columns: %v", err)
	}
	snapshot := func() map[string]string {
		t.Helper()
		var tables []string
		if err := tx.Raw(`SELECT table_name FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'
			AND table_name NOT IN ('repositories', ?) ORDER BY table_name`, repoverify.SettingsTable).Scan(&tables).Error; err != nil {
			t.Fatalf("list tables: %v", err)
		}
		out := make(map[string]string, len(tables))
		for _, name := range tables {
			var sum string
			if err := tx.Raw(fmt.Sprintf(`SELECT md5(COALESCE(string_agg(t::text, ',' ORDER BY t::text), '')) FROM %q t`, name)).Scan(&sum).Error; err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			out[name] = sum
		}
		return out
	}
	before := snapshot()

	if err := m.Migrate(tx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var row struct {
		Registrant, Owners, VerificationState, VerificationReason, Challenge string
		ForgeRepositoryID, ForgeOwnerID, ForgeFullName, ForgeDefaultBranch   string
	}
	if err := tx.Raw(`SELECT registrant, owners, verification_state, verification_reason, challenge,
		forge_repository_id, forge_owner_id, forge_full_name, forge_default_branch
		FROM repositories WHERE id = ?`, r1.ID).Scan(&row).Error; err != nil {
		t.Fatalf("read R1: %v", err)
	}
	if row.VerificationState != repoverify.StatePending || row.VerificationReason != repoverify.ReasonAwaitingProof {
		t.Fatalf("state/reason = %q/%q, want Pending/AwaitingProof", row.VerificationState, row.VerificationReason)
	}
	if row.Challenge == "" || row.Challenge == r1.Challenge {
		t.Fatal("R1 has no new challenge")
	}
	if row.Registrant != "" || row.Owners != "" {
		t.Fatalf("registrant/owners = %q/%q, want empty", row.Registrant, row.Owners)
	}
	if row.ForgeRepositoryID != "" || row.ForgeOwnerID != "" || row.ForgeFullName != "" || row.ForgeDefaultBranch != "" {
		t.Fatal("R1 keeps a forge identity")
	}
	after := snapshot()
	for name, sum := range before {
		if after[name] != sum {
			t.Fatalf("the migration changed the table %s", name)
		}
	}

	st, found, err := repoverify.StatusOf(ctx, tx, ivSessions(), r1.ID)
	if err != nil || !found {
		t.Fatalf("status of R1: found %t, err %v", found, err)
	}
	if st.ImportSource != repoverify.ImportLegacy || !st.ImportHolder {
		t.Fatalf("import_source = %q, holder %t, want legacy holder in observe", st.ImportSource, st.ImportHolder)
	}
}

// ---------------------------------------------------------------------------
// PLAT-DATA-40, "Pull request"
// ---------------------------------------------------------------------------

// The SQL DAO stores the number, the title, and the author of a qualifying
// candidate, writes pull_request_url only as NULL, and clears all of them
// when the registration verifies.
// Verifies: PLAT-DATA-40.02
func TestVerificationIntegrationPullRequestStored(t *testing.T) {
	ctx, _, _ := ivStart(t)
	ivSettings(t, repoverify.ModeEnforce, ivInstance)
	owner := ivOwner()
	url := "https://github.com/" + owner + "/app"
	forgeID, ownerID := ivForgeID(), ivForgeID()
	r1 := ivPending(t, ctx, url, "user-a", forgeID, ownerID)
	// A row written by an API server from before the title migration.
	if err := ivDB(ctx).Exec("UPDATE repositories SET pull_request_number = 7, pull_request_url = ? WHERE id = ?",
		url+"/pull/7", r1.ID).Error; err != nil {
		t.Fatalf("seed the old pull request: %v", err)
	}
	svc := repositories.NewRepositoryServiceWithOwners(ivDao(), &ivEvents{}, ivOwners{})
	prFile := ivFile(forgeID, r1.Challenge, "maint-1")

	o := ivFound(forgeID, ownerID, owner+"/app", nil)
	o.PullRequestsRead = true
	o.PullRequests = []repositories.PullRequestCandidate{{Number: 42, Title: "Register HyperShell", Author: "octo-dev", RegistrationFile: prFile}}
	if _, err := svc.ReportObservation(ctx, r1.ID, o); err != nil {
		t.Fatalf("report: %v", err)
	}
	stored := ivGet(t, ctx, r1.ID)
	if stored.PullRequestNumber == nil || *stored.PullRequestNumber != 42 ||
		stored.PullRequestTitle == nil || *stored.PullRequestTitle != "Register HyperShell" ||
		stored.PullRequestAuthor == nil || *stored.PullRequestAuthor != "octo-dev" {
		t.Fatal("the stored pull request is not #42 with its title and author")
	}
	if stored.PullRequestUrl != nil {
		t.Fatal("pull_request_url is not NULL")
	}

	merged := ivFound(forgeID, ownerID, owner+"/app", prFile)
	if _, err := svc.ReportObservation(ctx, r1.ID, merged); err != nil {
		t.Fatalf("report after the merge: %v", err)
	}
	stored = ivGet(t, ctx, r1.ID)
	if stored.VerificationState != repoverify.StateVerified {
		t.Fatalf("state = %s, want Verified", stored.VerificationState)
	}
	if stored.PullRequestNumber != nil || stored.PullRequestTitle != nil || stored.PullRequestAuthor != nil || stored.PullRequestUrl != nil {
		t.Fatal("the stored pull request is not cleared in Verified")
	}
}
