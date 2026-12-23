package repositories_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// fakeEventService is a no-op services.EventService: these tests cover service
// validation and the broker events are exercised by the gRPC/integration tests.
type fakeEventService struct{}

func (f *fakeEventService) Get(ctx context.Context, id string) (*api.Event, *errors.ServiceError) {
	return &api.Event{}, nil
}
func (f *fakeEventService) Create(ctx context.Context, event *api.Event) (*api.Event, *errors.ServiceError) {
	return event, nil
}
func (f *fakeEventService) Replace(ctx context.Context, event *api.Event) (*api.Event, *errors.ServiceError) {
	return event, nil
}
func (f *fakeEventService) Delete(ctx context.Context, id string) *errors.ServiceError { return nil }
func (f *fakeEventService) All(ctx context.Context) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}
func (f *fakeEventService) FindByIDs(ctx context.Context, ids []string) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}
func (f *fakeEventService) FindUnreconciled(ctx context.Context, olderThan time.Duration) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}

func (f *fakeEventService) DeleteReconciledBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	return 0, nil
}

func (f *fakeEventService) DeleteCreatedBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	return 0, nil
}
func (f *fakeEventService) FindBySourceAndType(ctx context.Context, source string, eventType api.EventType) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}

// fakeRepositoryDao is an in-memory RepositoryDao for service-level validation tests.
type fakeRepositoryDao struct {
	created             *repositories.Repository
	replaced            *repositories.Repository
	uniqueWrites        int
	secretSourceExists  bool
	referencingRuntimes []repositories.NamedResource
	// stored is the current record returned by Get (nil means an empty record).
	stored *repositories.Repository
	// otherURLs are the stored urls of the other live repositories the
	// unique-url writes compare against.
	otherURLs []string
	// statusWrites counts UpdateStatus calls; statusSet is the last value.
	statusWrites int
	statusSet    *string
	// secretWrites counts UpdateSecretSource calls.
	secretWrites int
}

func (f *fakeRepositoryDao) UpdateStatus(ctx context.Context, id string, status *string) (*repositories.Repository, error) {
	f.statusWrites++
	f.statusSet = status
	if f.stored == nil {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *f.stored
	cp.Status = status
	return &cp, nil
}

func (f *fakeRepositoryDao) GetForUpdate(ctx context.Context, id string) (*repositories.Repository, error) {
	return f.Get(ctx, id)
}

func (f *fakeRepositoryDao) Get(ctx context.Context, id string) (*repositories.Repository, error) {
	if f.stored != nil {
		cp := *f.stored
		return &cp, nil
	}
	return &repositories.Repository{}, nil
}

func (f *fakeRepositoryDao) conflicts(normalized string) bool {
	for _, u := range f.otherURLs {
		if repourl.Key(u) == repourl.Key(normalized) {
			return true
		}
	}
	return false
}

func (f *fakeRepositoryDao) CreateWithUniqueURL(ctx context.Context, r *repositories.Repository) (*repositories.Repository, error) {
	f.uniqueWrites++
	if f.conflicts(r.Url) {
		return nil, repositories.ErrURLConflict
	}
	f.created = r
	return r, nil
}

func (f *fakeRepositoryDao) UpdateSecretSource(ctx context.Context, id, secretSourceID string) (*repositories.Repository, error) {
	f.secretWrites++
	if f.stored == nil {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *f.stored
	cp.SecretSourceId = secretSourceID
	f.stored = &cp
	return &cp, nil
}

func (f *fakeRepositoryDao) Registrations(ctx context.Context) ([]repoverify.Registration, error) {
	return nil, nil
}

func (f *fakeRepositoryDao) VerificationContext(ctx context.Context) (repoverify.Context, error) {
	return repoverify.Context{Mode: repoverify.Current().Mode(), Now: time.Now().UTC()}, nil
}

func (f *fakeRepositoryDao) RequestVerification(ctx context.Context, id string, now time.Time, interval time.Duration) (*repositories.Repository, bool, error) {
	return f.stored, true, nil
}

func (f *fakeRepositoryDao) ApplyObservation(ctx context.Context, id string, apply repositories.ObservationApply) (repositories.ObservationResult, error) {
	next, err := apply(f.stored, nil)
	if err != nil {
		return repositories.ObservationResult{}, err
	}
	if next == nil {
		return repositories.ObservationResult{Repository: f.stored}, nil
	}
	f.stored = next
	return repositories.ObservationResult{Repository: next, Changed: true}, nil
}

func (f *fakeRepositoryDao) ExpirePending(ctx context.Context, c repoverify.Context, emit func(context.Context, string) error) ([]string, error) {
	return nil, nil
}

func (f *fakeRepositoryDao) BackfillChallenges(ctx context.Context, emit func(context.Context, string) error) ([]string, error) {
	return nil, nil
}

func (f *fakeRepositoryDao) Create(ctx context.Context, r *repositories.Repository) (*repositories.Repository, error) {
	f.created = r
	return r, nil
}

func (f *fakeRepositoryDao) Replace(ctx context.Context, r *repositories.Repository) (*repositories.Repository, error) {
	f.replaced = r
	return r, nil
}

func (f *fakeRepositoryDao) Delete(ctx context.Context, id string) error { return nil }

func (f *fakeRepositoryDao) FindByIDs(ctx context.Context, ids []string) (repositories.RepositoryList, error) {
	return repositories.RepositoryList{}, nil
}

func (f *fakeRepositoryDao) All(ctx context.Context) (repositories.RepositoryList, error) {
	return repositories.RepositoryList{}, nil
}

func (f *fakeRepositoryDao) VisibleIDs(ctx context.Context, username string) ([]string, error) {
	return []string{}, nil
}

func (f *fakeRepositoryDao) SecretSourceExists(ctx context.Context, id string) (bool, error) {
	return f.secretSourceExists, nil
}

func (f *fakeRepositoryDao) ReferencingAgentRuntimes(ctx context.Context, id string) ([]repositories.NamedResource, error) {
	return f.referencingRuntimes, nil
}

func (f *fakeRepositoryDao) ImportedResources(ctx context.Context, id string) ([]repositories.ImportedResource, error) {
	return nil, nil
}

func (f *fakeRepositoryDao) SoleGatewayOwners(ctx context.Context, id string) ([]repositories.SoleOwnerAccount, error) {
	return nil, nil
}

func (f *fakeRepositoryDao) RegisteredCITrustCount(ctx context.Context, id string) (int64, error) {
	return 0, nil
}

func (f *fakeRepositoryDao) DeleteImpactSummary(ctx context.Context, id string) (*repositories.DeleteImpact, error) {
	return repositories.NewDeleteImpact(nil, f.referencingRuntimes, nil, 0), nil
}

func (f *fakeRepositoryDao) LockForDelete(ctx context.Context, id string) error { return nil }

func (f *fakeRepositoryDao) LockForImportWrite(ctx context.Context, id string) error { return nil }

func validRepo() *repositories.Repository {
	return &repositories.Repository{
		Name:           "hypershell",
		Url:            "https://github.com/openshift-online/hypershell",
		Provider:       "github",
		SecretSourceId: "ss-1",
	}
}

func TestCreate_UnsupportedProvider(t *testing.T) {
	svc := repositories.NewRepositoryService(&fakeRepositoryDao{secretSourceExists: true}, &fakeEventService{})
	repo := validRepo()
	repo.Provider = "gitlab"
	_, err := svc.Create(context.Background(), repo)
	if err == nil || err.Code != errors.ErrorValidation {
		t.Fatalf("expected validation error for unsupported provider, got %v", err)
	}
}

// A set-but-nonexistent secret_source_id SHALL still be rejected with a validation
// error (the FK check runs for a non-empty value).
// Verifies: PLAT-DATA-10.03
func TestCreate_NonexistentSecretSource(t *testing.T) {
	svc := repositories.NewRepositoryService(&fakeRepositoryDao{secretSourceExists: false}, &fakeEventService{})
	_, err := svc.Create(context.Background(), validRepo())
	if err == nil || err.Code != errors.ErrorValidation {
		t.Fatalf("expected validation error for nonexistent secret source, got %v", err)
	}
}

// An empty secret_source_id SHALL be accepted (public repository, anonymous read):
// it must NOT be FK-validated and must NOT produce the "does not reference an
// existing SecretSource" error.
// Verifies: PLAT-DATA-10.02
func TestCreate_EmptySecretSource_Accepted(t *testing.T) {
	// secretSourceExists is false to prove the FK check is skipped for an empty value.
	dao := &fakeRepositoryDao{secretSourceExists: false}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	repo := validRepo()
	repo.SecretSourceId = ""
	created, err := svc.Create(context.Background(), repo)
	if err != nil {
		t.Fatalf("expected empty secret_source_id to be accepted, got %v", err)
	}
	if created.SecretSourceId != "" {
		t.Fatalf("expected empty secret_source_id to be preserved, got %q", created.SecretSourceId)
	}
}

// A set secret_source_id that references an existing SecretSource SHALL be accepted.
func TestCreate_ValidSecretSource_Accepted(t *testing.T) {
	dao := &fakeRepositoryDao{secretSourceExists: true}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	created, err := svc.Create(context.Background(), validRepo())
	if err != nil {
		t.Fatalf("expected valid secret_source_id to be accepted, got %v", err)
	}
	if created.SecretSourceId != "ss-1" {
		t.Fatalf("expected secret_source_id ss-1 to be preserved, got %q", created.SecretSourceId)
	}
}

func TestCreate_DefaultsImportPath(t *testing.T) {
	dao := &fakeRepositoryDao{secretSourceExists: true}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	if _, err := svc.Create(context.Background(), validRepo()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dao.created.ImportPath == nil || *dao.created.ImportPath != ".hypershell" {
		t.Fatalf("expected import_path defaulted to .hypershell, got %v", dao.created.ImportPath)
	}
}

// Verifies: PLAT-DATA-10.04, PLAT-DATA-46.02
func TestDelete_BlockedByReferencingAgentRuntime(t *testing.T) {
	dao := &fakeRepositoryDao{
		stored:              &repositories.Repository{Name: "R1"},
		referencingRuntimes: []repositories.NamedResource{{ID: "ar-1", Name: "reviewer"}},
	}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	err := svc.Delete(context.Background(), "repo-1")
	if err == nil || err.Code != errors.ErrorConflict {
		t.Fatalf("expected 409 conflict, got %v", err)
	}
	if err.HttpCode != http.StatusConflict {
		t.Fatalf("expected HTTP 409, got %d", err.HttpCode)
	}
	if !strings.HasPrefix(err.Reason, "repository_in_use: ") || !strings.Contains(err.Reason, "reviewer (ar-1)") {
		t.Fatalf("expected a repository_in_use reason naming reviewer (ar-1), got %q", err.Reason)
	}
}

func TestDelete_Unreferenced(t *testing.T) {
	svc := repositories.NewRepositoryService(&fakeRepositoryDao{}, &fakeEventService{})
	if err := svc.Delete(context.Background(), "repo-1"); err != nil {
		t.Fatalf("unexpected error deleting unreferenced repository: %v", err)
	}
}

// Verifies: PLAT-DATA-10.07
func TestCreate_StoresNormalizedURL(t *testing.T) {
	dao := &fakeRepositoryDao{secretSourceExists: true}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	repo := validRepo()
	repo.Url = "git@GitHub.com:acme/app.git"
	created, err := svc.Create(context.Background(), repo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if created.Url != "https://github.com/acme/app" || dao.created.Url != "https://github.com/acme/app" {
		t.Fatalf("expected stored url https://github.com/acme/app, got %q", dao.created.Url)
	}
}

// Verifies: PLAT-DATA-10.08
func TestCreate_RejectsOtherURLForms(t *testing.T) {
	for _, raw := range []string{
		"http://github.com/acme/app",
		"ssh://git@github.com/acme/app.git",
		"https://token@github.com/acme/app",
		"https://github.com",
		"https://github.com/acme",
		"https://github.com/acme/app?ref=main",
		"https://github.com/acme/app#readme",
	} {
		dao := &fakeRepositoryDao{secretSourceExists: true}
		svc := repositories.NewRepositoryService(dao, &fakeEventService{})
		repo := validRepo()
		repo.Url = raw
		_, err := svc.Create(context.Background(), repo)
		if err == nil || err.HttpCode != http.StatusBadRequest {
			t.Fatalf("url %q: expected 400, got %v", raw, err)
		}
		if dao.created != nil || dao.uniqueWrites != 0 {
			t.Fatalf("url %q: expected no write", raw)
		}
	}
}

// Verifies: PLAT-DATA-10.05
func TestCreate_DuplicateNormalizedURLConflicts(t *testing.T) {
	for _, raw := range []string{
		"https://GitHub.com/OpenShift-Online/HyperShell.git/",
		"git@github.com:openshift-online/hypershell.git",
		"https://github.com/openshift-online/hypershell.git.git",
		"https://github.com/openshift-online/hypershell.git.git.git",
	} {
		dao := &fakeRepositoryDao{secretSourceExists: true, otherURLs: []string{"https://github.com/openshift-online/hypershell"}}
		svc := repositories.NewRepositoryService(dao, &fakeEventService{})
		repo := validRepo()
		repo.Url = raw
		_, err := svc.Create(context.Background(), repo)
		if err == nil || err.HttpCode != http.StatusConflict {
			t.Fatalf("url %q: expected 409, got %v", raw, err)
		}
		if !strings.HasPrefix(err.Reason, "repository_url_conflict: ") {
			t.Fatalf("url %q: reason %q lacks repository_url_conflict prefix", raw, err.Reason)
		}
		n, _ := repourl.Normalize(raw)
		if !strings.Contains(err.Reason, n) {
			t.Fatalf("url %q: reason %q does not name normalized url %q", raw, err.Reason, n)
		}
		if dao.created != nil {
			t.Fatalf("url %q: expected no record created", raw)
		}
	}
}

// A 400 for a rejected url does not echo the url, so user information such as
// a token never reaches the response body or a log.
// Verifies: PLAT-DATA-10
func TestCreate_InvalidURLErrorDoesNotEchoUserInfo(t *testing.T) {
	dao := &fakeRepositoryDao{secretSourceExists: true}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	repo := validRepo()
	repo.Url = "https://ghp_SECRET123@github.com/acme/app"
	_, err := svc.Create(context.Background(), repo)
	if err == nil || err.HttpCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %v", err)
	}
	if strings.Contains(err.Reason, "ghp_SECRET123") || strings.Contains(err.Error(), "ghp_SECRET123") {
		t.Fatalf("error echoes user information: %q", err.Reason)
	}
}

// A legacy stored url that is not an accepted form still counts for uniqueness
// when it normalizes to the same url.
func TestCreate_ConflictsWithLegacyStoredURL(t *testing.T) {
	dao := &fakeRepositoryDao{secretSourceExists: true, otherURLs: []string{"git@GitHub.com:acme/app.git/"}}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	repo := validRepo()
	repo.Url = "https://github.com/acme/app"
	if _, err := svc.Create(context.Background(), repo); err == nil || err.HttpCode != http.StatusConflict {
		t.Fatalf("expected 409, got %v", err)
	}
}

// A PATCH of a read-only field to another value is 400, and a PATCH that
// repeats the stored value changes nothing (PLAT-DATA-10, "Writable after
// create").
// Verifies: PLAT-DATA-10.10
func TestPatch_ReadOnlyFieldsRefused(t *testing.T) {
	current := validRepo()
	current.ID = "repo-1"
	branch := "main"
	current.DefaultBranch = &branch
	other := "develop"
	tests := []struct {
		name  string
		patch repositories.RepositoryPatchRequest
	}{
		{"name", repositories.RepositoryPatchRequest{Name: ptr("renamed")}},
		{"url", repositories.RepositoryPatchRequest{Url: ptr("https://github.com/acme/app")}},
		{"provider", repositories.RepositoryPatchRequest{Provider: ptr("gitlab")}},
		{"default_branch", repositories.RepositoryPatchRequest{DefaultBranch: &other}},
		{"import_path", repositories.RepositoryPatchRequest{ImportPath: ptr("deploy")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dao := &fakeRepositoryDao{secretSourceExists: true, stored: current}
			svc := repositories.NewRepositoryService(dao, &fakeEventService{})
			_, err := svc.Patch(context.Background(), "repo-1", tc.patch)
			if err == nil || err.HttpCode != http.StatusBadRequest || !strings.Contains(err.Reason, tc.name) {
				t.Fatalf("Patch(%s) = %v, want 400 naming the field", tc.name, err)
			}
			if dao.secretWrites != 0 {
				t.Fatalf("a refused PATCH wrote")
			}
		})
	}
	dao := &fakeRepositoryDao{secretSourceExists: true, stored: current}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	if _, err := svc.Patch(context.Background(), "repo-1", repositories.RepositoryPatchRequest{
		Name: ptr(current.Name), Url: ptr(current.Url), DefaultBranch: &branch,
	}); err != nil {
		t.Fatalf("PATCH of unchanged read-only values = %v, want success", err)
	}
	// Another accepted spelling of the stored url is the stored value.
	for _, same := range []string{
		"git@github.com:openshift-online/hypershell.git",
		"https://github.com/openshift-online/hypershell.git/",
		"https://GitHub.com/openshift-online/hypershell",
	} {
		dao := &fakeRepositoryDao{secretSourceExists: true, stored: current}
		svc := repositories.NewRepositoryService(dao, &fakeEventService{})
		got, err := svc.Patch(context.Background(), "repo-1", repositories.RepositoryPatchRequest{Url: ptr(same)})
		if err != nil {
			t.Fatalf("PATCH url %q = %v, want success", same, err)
		}
		if got.Url != current.Url || dao.secretWrites != 0 {
			t.Fatalf("PATCH url %q changed the Repository: url %q, writes %d", same, got.Url, dao.secretWrites)
		}
	}
	for _, other := range []string{"https://github.com/openshift-online/other", "git@gitlab.com:openshift-online/hypershell.git"} {
		dao := &fakeRepositoryDao{secretSourceExists: true, stored: current}
		svc := repositories.NewRepositoryService(dao, &fakeEventService{})
		_, err := svc.Patch(context.Background(), "repo-1", repositories.RepositoryPatchRequest{Url: ptr(other)})
		if err == nil || err.HttpCode != http.StatusBadRequest || !strings.HasPrefix(err.Reason, "repository_field_read_only: ") {
			t.Fatalf("PATCH url %q = %v, want 400 repository_field_read_only", other, err)
		}
	}
}

// Owners may PATCH secret_source_id (PLAT-DATA-10, "Writable after create").
func TestPatch_SecretSource(t *testing.T) {
	current := validRepo()
	current.ID = "repo-1"
	dao := &fakeRepositoryDao{secretSourceExists: true, stored: current}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	updated, err := svc.Patch(context.Background(), "repo-1", repositories.RepositoryPatchRequest{SecretSourceId: ptr("ss-2")})
	if err != nil {
		t.Fatalf("Patch() = %v", err)
	}
	if dao.secretWrites != 1 || updated.SecretSourceId != "ss-2" {
		t.Fatalf("secret_source_id not written: writes=%d value=%q", dao.secretWrites, updated.SecretSourceId)
	}
	dao.secretSourceExists = false
	if _, err := svc.Patch(context.Background(), "repo-1", repositories.RepositoryPatchRequest{SecretSourceId: ptr("ss-missing")}); err == nil || err.HttpCode != http.StatusBadRequest {
		t.Fatalf("Patch(missing secret source) = %v, want 400", err)
	}
}

func ptr(s string) *string { return &s }

// The status-only write changes only status: it keeps a stored url that is not
// normalized and that another Repository shares, keeps an empty import_path, and
// never runs the url uniqueness check (SEC-RBAC-38, "Repository status write").
// Verifies: SEC-RBAC-38.08
func TestUpdateStatus_ChangesOnlyStatus(t *testing.T) {
	stored := validRepo()
	stored.ID = "repo-1"
	stored.Url = "https://GitHub.com/acme/app.git"
	empty := ""
	stored.ImportPath = &empty
	dao := &fakeRepositoryDao{stored: stored, otherURLs: []string{"https://github.com/acme/app"}}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	line := "PlatformServiceAccount/ci-bot: prune_refused: the account is the only owner of a gateway"
	got, err := svc.UpdateStatus(context.Background(), "repo-1", &line)
	if err != nil {
		t.Fatalf("UpdateStatus error = %v", err)
	}
	if got.Status == nil || *got.Status != line {
		t.Fatalf("status = %v, want %q", got.Status, line)
	}
	if got.Url != stored.Url || got.ImportPath == nil || *got.ImportPath != "" {
		t.Fatalf("other fields changed: url=%q import_path=%v", got.Url, got.ImportPath)
	}
	if dao.uniqueWrites != 0 || dao.replaced != nil {
		t.Fatalf("status write ran a full replace (uniqueWrites=%d replaced=%v)", dao.uniqueWrites, dao.replaced)
	}
}

func TestUpdateStatus_NotFound(t *testing.T) {
	svc := repositories.NewRepositoryService(&fakeRepositoryDao{}, &fakeEventService{})
	empty := ""
	if _, err := svc.UpdateStatus(context.Background(), "ghost", &empty); err == nil || err.Code != errors.ErrorNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}
