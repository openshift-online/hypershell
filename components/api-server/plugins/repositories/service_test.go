package repositories_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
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
func (f *fakeEventService) FindBySourceAndType(ctx context.Context, source string, eventType api.EventType) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}

// fakeRepositoryDao is an in-memory RepositoryDao for service-level validation tests.
type fakeRepositoryDao struct {
	created             *repositories.Repository
	replaced            *repositories.Repository
	uniqueWrites        int
	secretSourceExists  bool
	referencingRuntimes []string
	// stored is the current record returned by Get (nil means an empty record).
	stored *repositories.Repository
	// otherURLs are the stored urls of the other live repositories the
	// unique-url writes compare against.
	otherURLs []string
	// statusWrites counts UpdateStatus calls; statusSet is the last value.
	statusWrites int
	statusSet    *string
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

func (f *fakeRepositoryDao) ReplaceWithUniqueURL(ctx context.Context, r *repositories.Repository) (*repositories.Repository, error) {
	f.uniqueWrites++
	if f.conflicts(r.Url) {
		return nil, repositories.ErrURLConflict
	}
	f.replaced = r
	return r, nil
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

func (f *fakeRepositoryDao) SecretSourceExists(ctx context.Context, id string) (bool, error) {
	return f.secretSourceExists, nil
}

func (f *fakeRepositoryDao) ReferencingAgentRuntimeIDs(ctx context.Context, id string) ([]string, error) {
	return f.referencingRuntimes, nil
}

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

func TestDelete_BlockedByReferencingAgentRuntime(t *testing.T) {
	svc := repositories.NewRepositoryService(&fakeRepositoryDao{referencingRuntimes: []string{"ar-1"}}, &fakeEventService{})
	err := svc.Delete(context.Background(), "repo-1")
	if err == nil || err.Code != errors.ErrorConflict {
		t.Fatalf("expected 409 conflict, got %v", err)
	}
	if err.HttpCode != http.StatusConflict {
		t.Fatalf("expected HTTP 409, got %d", err.HttpCode)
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

// An update that does not change url SHALL NOT re-validate a legacy stored value.
func TestReplace_UnchangedLegacyURLNotRevalidated(t *testing.T) {
	legacy := validRepo()
	legacy.ID = "repo-1"
	legacy.Url = "u"
	dao := &fakeRepositoryDao{secretSourceExists: true, stored: legacy}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	update := *legacy
	branch := "develop"
	update.DefaultBranch = &branch
	updated, err := svc.Replace(context.Background(), &update)
	if err != nil {
		t.Fatalf("expected update of other fields to succeed, got %v", err)
	}
	if updated.Url != "u" || dao.uniqueWrites != 0 {
		t.Fatalf("expected legacy url kept and no unique-url write, got url %q writes %d", updated.Url, dao.uniqueWrites)
	}
}

func TestReplace_ChangedURLValidatedAndNormalized(t *testing.T) {
	current := validRepo()
	current.ID = "repo-1"
	dao := &fakeRepositoryDao{secretSourceExists: true, stored: current}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})

	bad := *current
	bad.Url = "http://github.com/acme/app"
	if _, err := svc.Replace(context.Background(), &bad); err == nil || err.HttpCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid url update, got %v", err)
	}

	good := *current
	good.Url = "git@GitHub.com:acme/app.git"
	updated, err := svc.Replace(context.Background(), &good)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Url != "https://github.com/acme/app" || dao.uniqueWrites != 1 {
		t.Fatalf("expected normalized url via unique write, got %q writes %d", updated.Url, dao.uniqueWrites)
	}
}

func TestReplace_ChangedURLConflicts(t *testing.T) {
	current := validRepo()
	current.ID = "repo-1"
	dao := &fakeRepositoryDao{secretSourceExists: true, stored: current, otherURLs: []string{"https://github.com/acme/app"}}
	svc := repositories.NewRepositoryService(dao, &fakeEventService{})
	update := *current
	update.Url = "https://github.com/ACME/app.git"
	_, err := svc.Replace(context.Background(), &update)
	if err == nil || err.HttpCode != http.StatusConflict || !strings.HasPrefix(err.Reason, "repository_url_conflict: https://github.com/ACME/app") {
		t.Fatalf("expected 409 repository_url_conflict, got %v", err)
	}
	if dao.replaced != nil {
		t.Fatal("expected no write on conflict")
	}
}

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
	line := "PlatformServiceAccount/ci-bot: repository_url_not_unique: shared url"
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
