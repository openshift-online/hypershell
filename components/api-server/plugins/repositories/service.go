package repositories

import (
	"context"
	stderrors "errors"
	"strings"

	"gorm.io/gorm"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
)

// repositoryEventSource is the event broker Source string for Repository
// mutations. The gRPC watch handler filters the shared broker fan-out on this
// value, so it MUST match the Source written here on create/update/delete.
const repositoryEventSource = "Repositories"

// supportedProviders is the set of provider types a Repository credential may target.
var supportedProviders = map[string]bool{
	"github": true,
}

// defaultImportPath is applied when a Repository is registered without an explicit import_path.
const defaultImportPath = ".hypershell"

type RepositoryService interface {
	Get(ctx context.Context, id string) (*Repository, *errors.ServiceError)
	Create(ctx context.Context, repository *Repository) (*Repository, *errors.ServiceError)
	Replace(ctx context.Context, repository *Repository) (*Repository, *errors.ServiceError)
	// UpdateStatus sets only the derived status of Repository id (SEC-RBAC-38,
	// "Repository status write"). It does not normalize import_path, re-validate
	// or normalize url, or check url uniqueness, so the import can report
	// repository_url_not_unique (PLAT-PSA-27).
	UpdateStatus(ctx context.Context, id string, status *string) (*Repository, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	All(ctx context.Context) (RepositoryList, *errors.ServiceError)
	FindByIDs(ctx context.Context, ids []string) (RepositoryList, *errors.ServiceError)
}

func NewRepositoryService(dao RepositoryDao, events services.EventService) RepositoryService {
	return &sqlRepositoryService{dao: dao, events: events}
}

var _ RepositoryService = &sqlRepositoryService{}

type sqlRepositoryService struct {
	dao    RepositoryDao
	events services.EventService
}

func (s *sqlRepositoryService) Get(ctx context.Context, id string) (*Repository, *errors.ServiceError) {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("Repository", "id", id, err)
	}
	return item, nil
}

// validate enforces the provider vocabulary and the SecretSource foreign key.
func (s *sqlRepositoryService) validate(ctx context.Context, repository *Repository) *errors.ServiceError {
	if !supportedProviders[repository.Provider] {
		return errors.Validation("unsupported provider %q; supported providers: github", repository.Provider)
	}
	// secret_source_id is optional: a public repository is registered with no
	// credential and read anonymously. Only FK-validate a non-empty value; an empty
	// value must not trigger the "does not reference an existing SecretSource" error.
	if repository.SecretSourceId == "" {
		return nil
	}
	exists, err := s.dao.SecretSourceExists(ctx, repository.SecretSourceId)
	if err != nil {
		return errors.GeneralError("Unable to validate secret_source_id: %s", err)
	}
	if !exists {
		return errors.Validation("secret_source_id %q does not reference an existing SecretSource", repository.SecretSourceId)
	}
	return nil
}

// urlConflictReasonPrefix starts the reason of the 409 returned when a
// Repository url is already registered (PLAT-DATA-10, "Unique URL").
const urlConflictReasonPrefix = "repository_url_conflict: "

// normalizeURL returns the normalized form of an accepted Repository url, or a
// 400 validation error for any other value (PLAT-DATA-10, "Accepted URL forms").
func normalizeURL(raw string) (string, *errors.ServiceError) {
	normalized, err := repourl.Normalize(raw)
	if err != nil {
		// The raw value is not echoed: it can carry user information such
		// as a token, and validation errors can reach logs.
		return "", errors.Validation("invalid url: %s", err)
	}
	return normalized, nil
}

// uniqueWriteError maps a unique-url DAO write error: a url conflict is a 409
// whose reason names the normalized url; any other error is a 500.
func uniqueWriteError(op, normalizedURL string, err error) *errors.ServiceError {
	if stderrors.Is(err, ErrURLConflict) {
		return errors.Conflict("%s%s", urlConflictReasonPrefix, normalizedURL)
	}
	return errors.GeneralError("Unable to %s repository: %s", op, err)
}

func (s *sqlRepositoryService) Create(ctx context.Context, repository *Repository) (*Repository, *errors.ServiceError) {
	if repository.ImportPath == nil || *repository.ImportPath == "" {
		p := defaultImportPath
		repository.ImportPath = &p
	}
	normalized, svcErr := normalizeURL(repository.Url)
	if svcErr != nil {
		return nil, svcErr
	}
	repository.Url = normalized
	if svcErr := s.validate(ctx, repository); svcErr != nil {
		return nil, svcErr
	}
	item, err := s.dao.CreateWithUniqueURL(ctx, repository)
	if err != nil {
		return nil, uniqueWriteError("create", repository.Url, err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    repositoryEventSource,
		SourceID:  item.ID,
		EventType: api.CreateEventType,
	}); evErr != nil {
		return nil, services.HandleCreateError("Repository", evErr)
	}
	return item, nil
}

func (s *sqlRepositoryService) Replace(ctx context.Context, repository *Repository) (*Repository, *errors.ServiceError) {
	if repository.ImportPath == nil || *repository.ImportPath == "" {
		p := defaultImportPath
		repository.ImportPath = &p
	}
	// Only an update that changes url is validated and uniqueness-checked: an
	// update of other fields keeps a legacy stored url as it is (PLAT-DATA-10).
	current, err := s.dao.Get(ctx, repository.ID)
	if err != nil {
		return nil, services.HandleGetError("Repository", "id", repository.ID, err)
	}
	urlChanged := repository.Url != current.Url
	if urlChanged {
		normalized, svcErr := normalizeURL(repository.Url)
		if svcErr != nil {
			return nil, svcErr
		}
		repository.Url = normalized
	}
	if svcErr := s.validate(ctx, repository); svcErr != nil {
		return nil, svcErr
	}
	var item *Repository
	if urlChanged {
		item, err = s.dao.ReplaceWithUniqueURL(ctx, repository)
	} else {
		item, err = s.dao.Replace(ctx, repository)
	}
	if err != nil {
		return nil, uniqueWriteError("update", repository.Url, err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    repositoryEventSource,
		SourceID:  item.ID,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return nil, services.HandleUpdateError("Repository", evErr)
	}
	return item, nil
}

func (s *sqlRepositoryService) UpdateStatus(ctx context.Context, id string, status *string) (*Repository, *errors.ServiceError) {
	item, err := s.dao.UpdateStatus(ctx, id, status)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, services.HandleGetError("Repository", "id", id, err)
		}
		return nil, services.HandleUpdateError("Repository", err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    repositoryEventSource,
		SourceID:  item.ID,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return nil, services.HandleUpdateError("Repository", evErr)
	}
	return item, nil
}

func (s *sqlRepositoryService) Delete(ctx context.Context, id string) *errors.ServiceError {
	refs, err := s.dao.ReferencingAgentRuntimeIDs(ctx, id)
	if err != nil {
		return errors.GeneralError("Unable to check repository references: %s", err)
	}
	if len(refs) > 0 {
		return errors.Conflict("Repository %s is still referenced by AgentRuntime(s): %s", id, strings.Join(refs, ", "))
	}
	if err := s.dao.Delete(ctx, id); err != nil {
		return errors.GeneralError("Unable to delete repository: %s", err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    repositoryEventSource,
		SourceID:  id,
		EventType: api.DeleteEventType,
	}); evErr != nil {
		return services.HandleDeleteError("Repository", evErr)
	}
	return nil
}

func (s *sqlRepositoryService) All(ctx context.Context) (RepositoryList, *errors.ServiceError) {
	items, err := s.dao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to get all repositories: %s", err)
	}
	return items, nil
}

func (s *sqlRepositoryService) FindByIDs(ctx context.Context, ids []string) (RepositoryList, *errors.ServiceError) {
	items, err := s.dao.FindByIDs(ctx, ids)
	if err != nil {
		return nil, errors.GeneralError("Unable to get repositories: %s", err)
	}
	return items, nil
}
