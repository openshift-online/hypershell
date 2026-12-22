package repositories

import (
	"context"
	stderrors "errors"
	"log/slog"
	"math"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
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

// VerifyRequestInterval is the shortest time between two accepted
// verification requests of one Repository (PLAT-DATA-43).
const VerifyRequestInterval = 60 * time.Second

// Reason prefixes of the REST errors of PLAT-DATA-10, PLAT-DATA-37,
// PLAT-DATA-38, and PLAT-DATA-43.
const (
	urlConflictReasonPrefix             = "repository_url_conflict: "
	fieldReadOnlyReasonPrefix           = "repository_field_read_only: "
	hostNotSupportedReasonPrefix        = "repository_host_not_supported: "
	notPublicReasonPrefix               = "repository_not_public: "
	urlNotCanonicalReasonPrefix         = "repository_url_not_canonical: "
	forgeUnavailableReasonPrefix        = "forge_unavailable: "
	pendingLimitReasonPrefix            = "repository_pending_limit: "
	registrationClosedReasonPrefix      = "repository_registration_closed: "
	verificationUnavailableReasonPrefix = "repository_verification_unavailable: "
	verifyRateLimitedReasonPrefix       = "repository_verify_rate_limited: "
)

type RepositoryService interface {
	Get(ctx context.Context, id string) (*Repository, *errors.ServiceError)
	Create(ctx context.Context, repository *Repository) (*Repository, *errors.ServiceError)
	// Patch applies a REST PATCH or a gRPC update of a user: only
	// secret_source_id changes (PLAT-DATA-10, "Writable after create").
	Patch(ctx context.Context, id string, patch RepositoryPatchRequest) (*Repository, *errors.ServiceError)
	// UpdateStatus sets only the derived status of Repository id (SEC-RBAC-38,
	// "Repository status write"). It changes no verification field.
	UpdateStatus(ctx context.Context, id string, status *string) (*Repository, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	// DeleteAs is Delete with authorize checked against the Repository as read
	// under the delete's lock (PLAT-DATA-46).
	DeleteAs(ctx context.Context, id string, authorize func(*Repository) *errors.ServiceError) *errors.ServiceError
	All(ctx context.Context) (RepositoryList, *errors.ServiceError)
	FindByIDs(ctx context.Context, ids []string) (RepositoryList, *errors.ServiceError)
	// VisibleIDs returns the ids of the registrations that are visible to
	// username without platform:admin: the registrant or an owner, matched
	// exactly (PLAT-DATA-41, "Visible registrations").
	VisibleIDs(ctx context.Context, username string) ([]string, *errors.ServiceError)
	// Statuses returns the computed status of every live Repository and the
	// context of the computation (PLAT-DATA-44).
	Statuses(ctx context.Context) (map[string]repoverify.Status, repoverify.Context, *errors.ServiceError)
	// RequestVerification is the verification request of PLAT-DATA-43, for a
	// caller that the handler authorized. retryAfter is set on a 429.
	RequestVerification(ctx context.Context, id string) (repo *Repository, retryAfter int, svcErr *errors.ServiceError)
	// ReportObservation applies an observation report of the control plane
	// (PLAT-DATA-40). It returns a gRPC status error.
	ReportObservation(ctx context.Context, id string, o *Observation) (*Repository, error)
	// ExpirePending stores Expired for each expired Pending registration and
	// emits its update event (PLAT-DATA-38, "Expiry").
	ExpirePending(ctx context.Context) error
	// BackfillChallenges gives each registration with no challenge its own
	// challenge and, when it has no state, the state Pending (PLAT-DATT-01.04).
	BackfillChallenges(ctx context.Context) error
	// DeleteImpact is what a delete of Repository id removes, and what would
	// refuse it, at read time (PLAT-DATA-46, "What a delete removes").
	DeleteImpact(ctx context.Context, id string) (*DeleteImpact, *errors.ServiceError)
	// LockForImportWrite serializes an import write for Repository id with a
	// delete of it, until the transaction of ctx ends (PLAT-DATA-46, "Import
	// writes"). The caller reads the Repository after it.
	LockForImportWrite(ctx context.Context, id string) error
}

func NewRepositoryService(dao RepositoryDao, events services.EventService) RepositoryService {
	return NewRepositoryServiceWithOwners(dao, events, directoryOwnerChecker{})
}

// NewRepositoryServiceWithOwners is NewRepositoryService with the owner
// validation of PLAT-DATA-39.
func NewRepositoryServiceWithOwners(dao RepositoryDao, events services.EventService, owners ownerChecker) RepositoryService {
	return newRepositoryService(dao, events, owners, nil)
}

// newRepositoryService is the service with the remover of the imported
// resources of a delete (PLAT-DATA-46). With a nil remover, a delete of a
// Repository that imported a resource is incomplete (503).
func newRepositoryService(dao RepositoryDao, events services.EventService, owners ownerChecker, remover importedResourceRemover) *sqlRepositoryService {
	return &sqlRepositoryService{dao: dao, events: events, owners: owners, remover: remover}
}

var _ RepositoryService = &sqlRepositoryService{}

type sqlRepositoryService struct {
	dao     RepositoryDao
	events  services.EventService
	owners  ownerChecker
	remover importedResourceRemover
}

// httpError is a ServiceError with an HTTP status that the error code table
// has no entry for (429, 503). Its reason is safe to send: the repository
// handlers write it as is (see writeServiceError).
func httpError(httpCode int, reason string, values ...interface{}) *errors.ServiceError {
	e := errors.BadRequest(reason, values...)
	e.HttpCode = httpCode
	return e
}

func (s *sqlRepositoryService) Get(ctx context.Context, id string) (*Repository, *errors.ServiceError) {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("Repository", "id", id, err)
	}
	return item, nil
}

func (s *sqlRepositoryService) VisibleIDs(ctx context.Context, username string) ([]string, *errors.ServiceError) {
	ids, err := s.dao.VisibleIDs(ctx, username)
	if err != nil {
		return nil, errors.GeneralError("unable to resolve the visible repository registrations: %s", err)
	}
	return ids, nil
}

// validate enforces the provider vocabulary and the SecretSource foreign key.
func (s *sqlRepositoryService) validate(ctx context.Context, repository *Repository) *errors.ServiceError {
	if !supportedProviders[repository.Provider] {
		return errors.Validation("unsupported provider %q; supported providers: github", repository.Provider)
	}
	return s.validateSecretSource(ctx, repository.SecretSourceId)
}

// validateSecretSource FK-validates a non-empty secret_source_id. An empty
// value is a public repository with no credential.
func (s *sqlRepositoryService) validateSecretSource(ctx context.Context, secretSourceID string) *errors.ServiceError {
	if secretSourceID == "" {
		return nil
	}
	exists, err := s.dao.SecretSourceExists(ctx, secretSourceID)
	if err != nil {
		return errors.GeneralError("Unable to validate secret_source_id: %s", err)
	}
	if !exists {
		return errors.Validation("secret_source_id %q does not reference an existing SecretSource", secretSourceID)
	}
	return nil
}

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
	if stderrors.Is(err, ErrPendingLimit) {
		return httpError(http.StatusTooManyRequests, "%syou hold %d pending registrations; delete one or verify it first",
			pendingLimitReasonPrefix, repoverify.PendingLimit)
	}
	return errors.GeneralError("Unable to %s repository: %s", op, err)
}

// callerUsername is the username of the authenticated caller, or "".
func callerUsername(ctx context.Context) string {
	payload, err := auth.GetAuthPayloadFromContext(ctx)
	if err != nil || payload == nil {
		return ""
	}
	return payload.Username
}

// pendingCount is the number of Pending registrations of registrant.
func pendingCount(all []repoverify.Registration, c repoverify.Context, registrant string) int {
	n := 0
	for _, r := range all {
		if r.Registrant == registrant && repoverify.EffectiveState(r, c) == repoverify.StatePending {
			n++
		}
	}
	return n
}

// Create runs the create checks of PLAT-DATA-37 in order: the field checks
// and the host rule, the pending limit, the public check, and the uniqueness
// check with the write.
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
	settings := repoverify.Current()
	vc, err := s.dao.VerificationContext(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to read the repository verification state: %s", err)
	}
	enforce := vc.Mode == repoverify.ModeEnforce

	challenge, err := repoverify.NewChallenge()
	if err != nil {
		return nil, errors.GeneralError("Unable to create the registration challenge: %s", err)
	}
	repository.Registrant = callerUsername(ctx)
	repository.Owners = ""
	repository.Challenge = challenge
	repository.VerificationState = repoverify.StatePending
	repository.VerificationReason = repoverify.ReasonAwaitingProof
	repository.ForgeRepositoryID, repository.ForgeOwnerID = "", ""
	repository.ForgeFullName, repository.ForgeDefaultBranch = "", ""
	repository.VerifiedAt, repository.VerifiedCommitSha = nil, ""
	clearPullRequest(repository)
	repository.VerificationRequestedAt = nil
	repository.Status = nil

	if !repoverify.HostSupported(repository.Provider, repository.Url) {
		if enforce {
			return nil, errors.Validation("%s%s: only github.com repositories are accepted", hostNotSupportedReasonPrefix, repository.Url)
		}
		repository.VerificationReason = repoverify.ReasonRepositoryHostNotSupported
	} else {
		if enforce && repository.Registrant != "" {
			all, err := s.dao.Registrations(ctx)
			if err != nil {
				return nil, errors.GeneralError("Unable to read repositories: %s", err)
			}
			if pendingCount(all, vc, repository.Registrant) >= repoverify.PendingLimit {
				return nil, httpError(http.StatusTooManyRequests, "%syou hold %d pending registrations; delete one or verify it first",
					pendingLimitReasonPrefix, repoverify.PendingLimit)
			}
		}
		// With no instance URL, verification is disabled (PLAT-DATA-37.08):
		// the create makes no forge request and records no identity.
		if !settings.Disabled() {
			if svcErr := applyForgeCheck(ctx, repository, enforce); svcErr != nil {
				return nil, svcErr
			}
		}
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

// applyForgeCheck is the public check of PLAT-DATA-37, "Result by mode".
func applyForgeCheck(ctx context.Context, repository *Repository, enforce bool) *errors.ServiceError {
	result := repoverify.Forge().PublicCheck(ctx, repourl.Path(repository.Url))
	setIdentity := func() {
		if result.Identity == nil {
			return
		}
		repository.ForgeRepositoryID = result.Identity.RepositoryID
		repository.ForgeOwnerID = result.Identity.OwnerID
		repository.ForgeFullName = result.Identity.FullName
		repository.ForgeDefaultBranch = result.Identity.DefaultBranch
	}
	switch result.Outcome {
	case repoverify.ForgePublic:
		setIdentity()
	case repoverify.ForgeNotPublic:
		if enforce {
			return errors.Validation("%s%s: the repository is not public on the forge", notPublicReasonPrefix, repository.Url)
		}
		repository.VerificationReason = repoverify.ReasonRepositoryNotPublic
	case repoverify.ForgeNotCanonical:
		canonical := "https://" + repoverify.SupportedGitHubHost + "/" + result.FullName
		if enforce {
			return errors.Validation("%s%s: register the canonical url %s", urlNotCanonicalReasonPrefix, repository.Url, canonical)
		}
		repository.VerificationReason = repoverify.ReasonRepositoryURLNotCanonical
		setIdentity()
	default:
		if enforce {
			return httpError(http.StatusServiceUnavailable, "%s%s: the forge did not answer the public check; try again later", forgeUnavailableReasonPrefix, repository.Url)
		}
		slog.WarnContext(ctx, "forge public check unavailable; the registration waits for proof")
	}
	return nil
}

func (s *sqlRepositoryService) Patch(ctx context.Context, id string, patch RepositoryPatchRequest) (*Repository, *errors.ServiceError) {
	current, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("Repository", "id", id, err)
	}
	readOnly := []struct {
		name  string
		value *string
		equal bool
	}{
		{"name", patch.Name, patch.Name != nil && *patch.Name == current.Name},
		{"url", patch.Url, patch.Url != nil && repourl.Key(*patch.Url) == repourl.Key(current.Url)},
		{"provider", patch.Provider, patch.Provider != nil && *patch.Provider == current.Provider},
		{"default_branch", patch.DefaultBranch, patch.DefaultBranch != nil && stringEqual(patch.DefaultBranch, current.DefaultBranch)},
		{"import_path", patch.ImportPath, patch.ImportPath != nil && stringEqual(patch.ImportPath, current.ImportPath)},
	}
	for _, f := range readOnly {
		if f.value != nil && !f.equal {
			return nil, errors.Validation("%s%s is set at create only", fieldReadOnlyReasonPrefix, f.name)
		}
	}
	if patch.SecretSourceId == nil || *patch.SecretSourceId == current.SecretSourceId {
		return current, nil
	}
	if svcErr := s.validateSecretSource(ctx, *patch.SecretSourceId); svcErr != nil {
		return nil, svcErr
	}
	item, err := s.dao.UpdateSecretSource(ctx, id, *patch.SecretSourceId)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, services.HandleGetError("Repository", "id", id, err)
		}
		return nil, services.HandleUpdateError("Repository", err)
	}
	if svcErr := s.emitUpdate(ctx, item.ID); svcErr != nil {
		return nil, svcErr
	}
	return item, nil
}

func (s *sqlRepositoryService) emitUpdate(ctx context.Context, id string) *errors.ServiceError {
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    repositoryEventSource,
		SourceID:  id,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return services.HandleUpdateError("Repository", evErr)
	}
	return nil
}

func (s *sqlRepositoryService) UpdateStatus(ctx context.Context, id string, status *string) (*Repository, *errors.ServiceError) {
	item, err := s.dao.UpdateStatus(ctx, id, status)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, services.HandleGetError("Repository", "id", id, err)
		}
		return nil, services.HandleUpdateError("Repository", err)
	}
	if svcErr := s.emitUpdate(ctx, item.ID); svcErr != nil {
		return nil, svcErr
	}
	return item, nil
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

func (s *sqlRepositoryService) Statuses(ctx context.Context) (map[string]repoverify.Status, repoverify.Context, *errors.ServiceError) {
	vc, err := s.dao.VerificationContext(ctx)
	if err != nil {
		return nil, repoverify.Context{}, errors.GeneralError("Unable to read the repository verification state: %s", err)
	}
	all, err := s.dao.Registrations(ctx)
	if err != nil {
		return nil, repoverify.Context{}, errors.GeneralError("Unable to read repositories: %s", err)
	}
	return repoverify.Compute(all, vc), vc, nil
}

func (s *sqlRepositoryService) RequestVerification(ctx context.Context, id string) (*Repository, int, *errors.ServiceError) {
	current, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, 0, services.HandleGetError("Repository", "id", id, err)
	}
	vc, err := s.dao.VerificationContext(ctx)
	if err != nil {
		return nil, 0, errors.GeneralError("Unable to read the repository verification state: %s", err)
	}
	if repoverify.Closed(repoverify.EffectiveState(registrationOf(current), vc)) {
		return nil, 0, errors.Conflict("%sthe registration is %s; create a new registration",
			registrationClosedReasonPrefix, repoverify.EffectiveState(registrationOf(current), vc))
	}
	if repoverify.Current().Disabled() {
		return nil, 0, httpError(http.StatusServiceUnavailable, "%sthe instance URL is not configured", verificationUnavailableReasonPrefix)
	}
	now := time.Now().UTC()
	item, accepted, err := s.dao.RequestVerification(ctx, id, now, VerifyRequestInterval)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, services.HandleGetError("Repository", "id", id, err)
		}
		return nil, 0, services.HandleUpdateError("Repository", err)
	}
	if !accepted {
		retry := 1
		if item.VerificationRequestedAt != nil {
			wait := item.VerificationRequestedAt.Add(VerifyRequestInterval).Sub(now)
			retry = int(math.Ceil(wait.Seconds()))
			if retry < 1 {
				retry = 1
			}
		}
		return nil, retry, httpError(http.StatusTooManyRequests, "%sa verification was requested less than 60 seconds ago", verifyRateLimitedReasonPrefix)
	}
	if svcErr := s.emitUpdate(ctx, item.ID); svcErr != nil {
		return nil, 0, svcErr
	}
	return item, 0, nil
}

func (s *sqlRepositoryService) ReportObservation(ctx context.Context, id string, o *Observation) (*Repository, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	current, err := s.dao.Get(ctx, id)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Errorf(codes.NotFound, "repository %s not found", id)
		}
		return nil, status.Errorf(codes.Internal, "read repository: %v", err)
	}
	vc, err := s.dao.VerificationContext(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read the repository verification state: %v", err)
	}
	effective := repoverify.EffectiveState(registrationOf(current), vc)
	if repoverify.Closed(effective) {
		if effective == repoverify.StateExpired && current.VerificationState == repoverify.StatePending {
			if expErr := s.ExpirePending(ctx); expErr != nil {
				slog.WarnContext(ctx, "storing an expired registration failed", "repository_id", id, "error", expErr)
			}
		}
		return nil, status.Error(codes.FailedPrecondition, reasonRegistrationClosed)
	}
	settings := repoverify.Current()
	if settings.Disabled() {
		return nil, status.Error(codes.FailedPrecondition, reasonVerificationUnavailable)
	}
	// The decision reads the directory, so it runs before the write
	// transaction. The transaction refuses the report only when an input of
	// the decision changed in between, and the control plane reports again.
	// url, provider, and challenge never change after create; the forge
	// identity changes only through a report. Other writes, such as a status
	// write of the import or a verification request, do not refuse it.
	d, err := decide(ctx, current, o, vc.Mode, settings.InstanceURL, s.owners)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	result, err := s.dao.ApplyObservation(ctx, id, func(stored *Repository, others []*Repository) (*Repository, error) {
		if stored.ForgeRepositoryID != current.ForgeRepositoryID || stored.ForgeOwnerID != current.ForgeOwnerID ||
			stored.Challenge != current.Challenge || stored.Url != current.Url || stored.Provider != current.Provider {
			return nil, status.Error(codes.Aborted, "the registration changed during the report; report again")
		}
		return applyDecision(stored, others, o, d, now)
	})
	if err != nil {
		if _, ok := status.FromError(err); ok {
			return nil, err
		}
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Errorf(codes.NotFound, "repository %s not found", id)
		}
		return nil, status.Errorf(codes.Internal, "apply the observation: %v", err)
	}
	if result.Changed {
		for _, changed := range append([]string{id}, result.Superseded...) {
			if svcErr := s.emitUpdate(ctx, changed); svcErr != nil {
				return nil, status.Errorf(codes.Internal, "emit the repository update event: %s", svcErr.Reason)
			}
		}
	}
	return result.Repository, nil
}

func (s *sqlRepositoryService) ExpirePending(ctx context.Context) error {
	vc, err := s.dao.VerificationContext(ctx)
	if err != nil {
		return err
	}
	_, err = s.dao.ExpirePending(ctx, vc, func(txCtx context.Context, id string) error {
		if svcErr := s.emitUpdate(txCtx, id); svcErr != nil {
			return svcErr.AsError()
		}
		return nil
	})
	return err
}

// BackfillChallenges gives each registration written with no challenge (by
// an API server from before the verification migration, during a rolling
// upgrade) its own challenge and the state Pending (PLAT-DATT-01.04).
func (s *sqlRepositoryService) BackfillChallenges(ctx context.Context) error {
	ids, err := s.dao.BackfillChallenges(ctx, func(txCtx context.Context, id string) error {
		if svcErr := s.emitUpdate(txCtx, id); svcErr != nil {
			return svcErr.AsError()
		}
		return nil
	})
	if len(ids) > 0 {
		slog.InfoContext(ctx, "repository challenges backfilled", "count", len(ids))
	}
	return err
}
